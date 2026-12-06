package drivers

import (
	"context"
	"fmt"
	"net/http"

	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/redis/go-redis/v9"
)

type Deps struct {
	Store      *db.Store
	Redis      *redis.Client
	Validator  *network.RequestValidator
	Middleware *network.Middleware
}

type Handler struct {
	Deps
}

func New(deps Deps) *Handler {
	return &Handler{Deps: deps}
}

const driverLocationKey = "driver:%v:location"

func (h *Handler) UpdateLocation(ctx context.Context, in *UpdateLocationInput, user *auth.UserAccessData) (*UpdateLocationOutput, error) {
	if !in.Location.Valid() {
		return nil, apperrors.Here(apperrors.InvalidLocation)
	}
	key := fmt.Sprintf(driverLocationKey, user.UserID)
	err := h.Redis.GeoAdd(ctx, key, &redis.GeoLocation{
		Name:      key,
		Longitude: in.Location.Longitude,
		Latitude:  in.Location.Latitude,
	}).Err()
	if err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, UpdateLocationResponse{
		OK: true,
	}, "driver location updated"), nil
}
