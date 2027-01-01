package router

import (
	"context"

	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/drivers"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/mohammed-r9/taxi-api/internal/health"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/mohammed-r9/taxi-api/internal/rides"
	"github.com/mohammed-r9/taxi-api/internal/users"
	"github.com/mohammed-r9/taxi-api/mailer"
	"github.com/mohammed-r9/taxi-api/storage"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

// Deps holds the shared dependencies passed to feature packages.
type Deps struct {
	Store           db.Querier
	Redis           *redis.Client
	Broker          *broker.Client
	Storage         storage.Store
	Hub             *drivers.Hub
	Validate        *network.RequestValidator
	Auth            *auth.Manager
	OSRM            *geo.OSRMClient
	BackendBaseURL  string
	FrontendBaseURL string
	IsDev           bool
	Logger          *zerolog.Logger
}

// Register initializes the HTTP engine and wires every feature's routes.
// It is the single composition root for the API.
func Register(api *network.Api, deps Deps) {
	api.Init()

	mw := network.NewMiddleware(deps.Store, deps.Redis, deps.Auth, deps.IsDev)

	health.Register(api)
	users.Register(api, users.Deps{
		Store:           deps.Store,
		Redis:           deps.Redis,
		Broker:          deps.Broker,
		Storage:         deps.Storage,
		BackendBaseURL:  deps.BackendBaseURL,
		FrontendBaseURL: deps.FrontendBaseURL,
		Auth:            deps.Auth,
		Validator:       deps.Validate,
		Middleware:      mw,
		Logger:          deps.Logger,
	})
	drivers.Register(api, drivers.Deps{
		Store:      deps.Store,
		Redis:      deps.Redis,
		Hub:        deps.Hub,
		Validator:  deps.Validate,
		Middleware: mw,
	})
	rides.Register(api, rides.Deps{
		Store:      deps.Store,
		Redis:      deps.Redis,
		Broker:     deps.Broker,
		OSRM:       deps.OSRM,
		Validator:  deps.Validate,
		Middleware: mw,
		Logger:     deps.Logger,
	})
}

// sets up every feature's NATS streams and consumers
func RegisterEvents(
	ctx context.Context,
	client *broker.Client,
	rdb *redis.Client,
	store db.Querier,
	m mailer.Mailer,
	backendBaseURL string,
	frontendBaseURL string,
	logger *zerolog.Logger,
) error {
	if err := users.RegisterEvents(ctx, client, m, backendBaseURL, frontendBaseURL, logger); err != nil {
		return err
	}

	features := []func(context.Context, *broker.Client, *redis.Client, db.Querier, *zerolog.Logger) error{
		rides.RegisterEvents,
	}

	for _, register := range features {
		if err := register(ctx, client, rdb, store, logger); err != nil {
			return err
		}
	}
	return nil
}
