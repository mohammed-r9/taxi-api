package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/drivers"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/mohammed-r9/taxi-api/internal/repository"
	"github.com/mohammed-r9/taxi-api/internal/router"
	"github.com/mohammed-r9/taxi-api/internal/scheduler"
	"github.com/mohammed-r9/taxi-api/mailer"
	"github.com/mohammed-r9/taxi-api/storage"
	"github.com/rs/zerolog"
)

const (
	shutdownTimeout = 5 * time.Second
	osrmTimeout     = 10 * time.Second
)

type application struct {
	addr      string
	env       env
	api       *network.Api
	db        *pgxpool.Pool
	broker    *broker.Client
	scheduler *scheduler.Scheduler
	storage   storage.Store
	mailer    mailer.Mailer
	wsHub     *drivers.Hub
	logger    *zerolog.Logger
}

func (a *application) run() error {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGINT,
		syscall.SIGTERM,
	)
	defer stop()

	server := echo.StartConfig{
		Address:         a.addr,
		GracefulTimeout: shutdownTimeout,
		OnShutdownError: func(err error) {
			a.logger.Error().Err(err).Msg("graceful shutdown failed")
		},
	}

	a.logger.Info().Str("addr", a.addr).Msg("server started")

	err := server.Start(ctx, a.api.Engine)
	if err != nil {
		a.logger.Err(err).Msg("error starting the server")
	}

	if ctx.Err() != nil {
		a.logger.Info().Msg("shutdown signal received")
	}

	a.shutdown()

	return err
}

func (a *application) shutdown() {
	if a.scheduler != nil {
		a.logger.Info().Msg("shutting down scheduler...")
		if err := a.scheduler.Shutdown(); err != nil {
			a.logger.Error().Err(err).Msg("scheduler shutdown failed")
		}
	}

	if a.wsHub != nil {
		a.logger.Info().Msg("closing websocket connections...")
		a.wsHub.Close()
	}

	if a.broker != nil {
		a.logger.Info().Msg("stopping broker consumers and draining connection...")
		a.broker.Close()
	}

	if a.db != nil {
		a.logger.Info().Msg("closing postgres pool...")
		a.db.Close()
	}

	a.logger.Info().Msg("server stopped")
}

func (a *application) mount() {
	logger := newLogger(a.env.Local)
	a.logger = logger

	e := echo.New()
	e.Logger = slog.New(zerolog.NewSlogHandler(*logger))
	e.Use(middleware.RequestIDWithConfig(middleware.RequestIDConfig{
		Generator: func() string {
			return "req_" + uuid.NewV4().String()
		},
	}))
	e.Use(network.RequestLogger(logger))
	e.Use(middleware.Recover())
	e.Use(middleware.CORS("*")) // TODO: add proper cors config

	authManager, err := auth.NewManager(auth.Config{
		JWTSecret:      a.env.JWTSecret,
		AccessTokenTTL: accessTokenTTL(a.env.Local),
		EncryptionKeys: map[int]string{
			1: a.env.MasterEncryptionKeyV1,
		},
	})
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to initialize auth")
	}

	postgres := db.InitDB(a.env.Postgres)
	redisdb := db.NewRedisClient(a.env.Redis)
	brokerClient, err := broker.Init(broker.Config{
		URL:  a.env.NatsURL,
		Name: "taxi-api",
	})
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to initialize broker")
	}
	storageClient, err := storage.Init(a.env.S3)
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to initialize storage")
	}
	mailerClient, err := mailer.Init(mailer.Config{
		APIKey:   a.env.ResendAPIKey,
		From:     a.env.MailFrom,
		FromName: a.env.MailFromName,
	})
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to initialize mailer")
	}
	store := repository.NewCachedQuerier(db.NewStore(postgres), repository.NewRedisCache(redisdb))
	if err := router.RegisterEvents(
		context.Background(),
		brokerClient,
		redisdb,
		store,
		mailerClient,
		a.env.BackendBaseURL,
		a.env.FrontendBaseURL,
		logger,
	); err != nil {
		logger.Fatal().Err(err).Msg("failed to register events")
	}
	wsHub, err := drivers.NewHub(brokerClient, logger)
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to initialize websocket hub")
	}
	validator := network.NewRequestValidator()

	sched, err := scheduler.Init(store, logger)
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to initialize scheduler")
	}

	a.db = postgres
	a.scheduler = sched
	a.broker = brokerClient
	a.storage = storageClient
	a.mailer = mailerClient
	a.wsHub = wsHub
	a.api = network.NewApi(e, validator)
	a.api.Logger = logger
	router.Register(a.api, router.Deps{
		Store:           store,
		Redis:           redisdb,
		Broker:          brokerClient,
		Storage:         storageClient,
		Hub:             wsHub,
		Validate:        validator,
		Auth:            authManager,
		OSRM:            geo.NewOSRMClient(a.env.OSRMBaseURL, &http.Client{Timeout: osrmTimeout}),
		BackendBaseURL:  a.env.BackendBaseURL,
		FrontendBaseURL: a.env.FrontendBaseURL,
		IsDev:           a.env.IsDev,
		Logger:          logger,
	})
}

func accessTokenTTL(local bool) time.Duration {
	if local {
		return 15 * time.Hour
	}
	return 15 * time.Minute
}

func newLogger(local bool) *zerolog.Logger {
	var out io.Writer = os.Stdout
	if local {
		out = zerolog.ConsoleWriter{Out: os.Stdout, TimeFormat: time.RFC3339}
	}

	logger := zerolog.New(out).With().Timestamp().Logger()
	return &logger
}
