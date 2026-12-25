package drivers

import (
	"context"
	"net/http"
	"strconv"

	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/redis/go-redis/v9"
)

type Deps struct {
	Store      db.Querier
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

const driverLocationsKey = "drivers:locations"

func (h *Handler) UpdateLocation(ctx context.Context, in *UpdateLocationInput, user *auth.UserAccessData) (*network.BaseResponse[struct{}], error) {
	if !in.Location.Valid() {
		return nil, apperrors.Here(apperrors.InvalidLocation)
	}

	err := h.Redis.GeoAdd(ctx, driverLocationsKey, &redis.GeoLocation{
		Name:      strconv.FormatInt(user.UserID, 10),
		Longitude: in.Location.Longitude,
		Latitude:  in.Location.Latitude,
	}).Err()
	if err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, struct{}{}, "driver location updated"), nil
}
