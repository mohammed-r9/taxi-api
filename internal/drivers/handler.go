package drivers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/redis/go-redis/v9"
	"github.com/uber/h3-go/v4"
)

type Deps struct {
	Store      db.Querier
	Redis      *redis.Client
	Hub        *Hub
	Validator  *network.RequestValidator
	Middleware *network.Middleware
}

type Handler struct {
	Deps
}

func New(deps Deps) *Handler {
	return &Handler{Deps: deps}
}

const (
	driverCellPrefix        = "drivers:h3:cell:"   // + h3 cell
	driverCurrentCellPrefix = "drivers:h3:driver:" // + driver id
	driverLocationPrefix    = "drivers:location:"  // + driver id
	DriverOnRideKey         = "drivers:on_ride"    // driver id -> ride id
	driverLocationTTL       = 5 * time.Minute
)

func DriverCellKey(cell h3.Cell) string {
	return driverCellPrefix + cell.String()
}

func DriverLocationKey(driverID string) string {
	return driverLocationPrefix + driverID
}

func driverCurrentCellKey(driverID string) string {
	return driverCurrentCellPrefix + driverID
}

func (h *Handler) UpdateLocation(ctx context.Context, in *UpdateLocationInput, user *auth.UserAccessData) (*network.BaseResponse[struct{}], error) {
	if !in.Location.Valid() {
		return nil, apperrors.Here(apperrors.InvalidLocation)
	}

	cell, err := geo.H3Cell(in.Location)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	locationJSON, err := json.Marshal(in.Location)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	driverID := strconv.FormatInt(user.UserID, 10)
	if err := h.Redis.Set(ctx, DriverLocationKey(driverID), locationJSON, driverLocationTTL).Err(); err != nil {
		return nil, apperrors.Here(err)
	}

	onRide, err := h.Redis.HExists(ctx, DriverOnRideKey, driverID).Result()
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if onRide {
		return network.NewSuccessResponse(http.StatusOK, struct{}{}, "driver location updated"), nil
	}

	cellKey := DriverCellKey(cell)
	currentCellKey := driverCurrentCellKey(driverID)
	oldCellKey, err := h.Redis.Get(ctx, currentCellKey).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, apperrors.Here(err)
	}

	if err := h.Redis.SAdd(ctx, cellKey, driverID).Err(); err != nil {
		return nil, apperrors.Here(err)
	}
	if oldCellKey != "" && oldCellKey != cellKey {
		if err := h.Redis.SRem(ctx, oldCellKey, driverID).Err(); err != nil {
			return nil, apperrors.Here(err)
		}
	}
	if err := h.Redis.Set(ctx, currentCellKey, cellKey, 0).Err(); err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, struct{}{}, "driver location updated"), nil
}
