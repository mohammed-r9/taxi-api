package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/mohammed-r9/taxi-api/internal/rides"
	"github.com/mohammed-r9/taxi-api/internal/router"
	"github.com/mohammed-r9/taxi-api/nats"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/rs/zerolog"
)

const shutdownTimeout = 5 * time.Second

type application struct {
	addr     string
	api      *network.Api
	db       *pgxpool.Pool
	nats     *nats.Client
	dispatch jetstream.ConsumeContext
	logger   *zerolog.Logger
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

	if ctx.Err() != nil {
		a.logger.Info().Msg("shutdown signal received")
	}

	a.shutdown()

	return err
}

func (a *application) shutdown() {
	if a.dispatch != nil {
		a.logger.Info().Msg("stopping ride dispatch consumer...")
		a.dispatch.Stop()
	}

	if a.nats != nil {
		a.logger.Info().Msg("draining nats connection...")
		a.nats.Close()
	}

	if a.db != nil {
		a.logger.Info().Msg("closing postgres pool...")
		a.db.Close()
	}

	a.logger.Info().Msg("server stopped")
}

func (a *application) mount() {
	logger := newLogger()
	a.logger = logger

	e := echo.New()
	e.Logger = slog.New(zerolog.NewSlogHandler(*logger))
	e.Use(middleware.RequestIDWithConfig(middleware.RequestIDConfig{
		Generator: func() string {
			return uuid.NewV4().String()
		},
	}))
	e.Use(network.RequestLogger(logger))
	e.Use(middleware.Recover())
	e.Use(middleware.CORS("*"))

	postgres := db.InitDB()
	redisdb := db.NewRedisClient(db.RedisConfig{
		Addr:     os.Getenv("REDIS_ADDR"),
		Password: os.Getenv("REDIS_PASSWORD"),
	})
	natsClient, err := nats.Init(nats.Config{
		URL:  os.Getenv("NATS_URL"),
		Name: "taxi-api",
	})
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to initialize nats")
	}
	if err := rides.EnsureRideStream(context.Background(), natsClient.JS); err != nil {
		logger.Fatal().Err(err).Msg("failed to ensure ride stream")
	}
	dispatch, err := rides.StartRideDispatchConsumer(context.Background(), natsClient.JS, logger)
	if err != nil {
		logger.Fatal().Err(err).Msg("failed to start ride dispatch consumer")
	}
	store := db.NewStore(postgres)
	validator := network.NewRequestValidator()

	a.db = postgres
	a.nats = natsClient
	a.dispatch = dispatch
	a.api = network.NewApi(e, validator)
	a.api.Logger = logger
	router.Register(a.api, router.Deps{
		Store:    store,
		Redis:    redisdb,
		Nats:     natsClient,
		Validate: validator,
	})
}

func newLogger() *zerolog.Logger {
	var out io.Writer = os.Stdout
	if os.Getenv("LOCAL") == "true" {
		out = zerolog.ConsoleWriter{Out: os.Stdout, TimeFormat: time.RFC3339}
	}

	logger := zerolog.New(out).With().Timestamp().Logger()
	return &logger
}
