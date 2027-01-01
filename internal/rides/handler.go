package rides

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/drivers"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

const (
	completionMaxDistanceMeters = 100
	acceptMaxDistanceMeters     = 2500
)

type Deps struct {
	Store      db.Querier
	Redis      *redis.Client
	Broker     *broker.Client
	OSRM       *geo.OSRMClient
	Validator  *network.RequestValidator
	Middleware *network.Middleware
	Logger     *zerolog.Logger
}

type Handler struct {
	Deps
}

func New(deps Deps) *Handler {
	if deps.Logger == nil {
		nop := zerolog.Nop()
		deps.Logger = &nop
	}
	return &Handler{Deps: deps}
}

func (h *Handler) RequestRide(ctx context.Context, in *RequestRideInput, user *auth.UserAccessData) (*network.BaseResponse[RequestRideResponse], error) {
	if !in.Origin.Valid() || !in.Destination.Valid() {
		return nil, apperrors.Here(apperrors.InvalidLocation)
	}

	hasRide, err := hasActiveRide(ctx, h.Redis, user.UserID)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	if hasRide {
		return nil, apperrors.Here(apperrors.UserAlreadyOnRide)
	}

	ride, err := newRideQuote(ctx, h.OSRM, user.UserID, in.Origin, in.Destination)
	if err != nil {
		return nil, apperrors.Here(err)
	}

	rideJson, err := json.Marshal(ride)
	if err != nil {
		return nil, apperrors.Here(err)
	}
	err = h.Redis.Set(ctx, rideQouteKey(user.UserID), rideJson, rideQouteExpiry).Err()
	if err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, RequestRideResponse{
		QouteID: ride.QouteID,
		Fare:    ride.Fare,
		ETA:     ride.ETA,
	}, "ride initialized successfully"), nil
}

func (h *Handler) ConfirmRide(ctx context.Context, in *ConfirmRideInput, user *auth.UserAccessData) (*network.BaseResponse[ConfirmRideResponse], error) {
	rideQouteJson, err := h.Redis.GetDel(ctx, rideQouteKey(user.UserID)).Result()
	if errors.Is(err, redis.Nil) {
		return nil, missingRideQouteError(ctx, h.Redis, user.UserID)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}

	ride := RideQoute{}
	err = json.Unmarshal([]byte(rideQouteJson), &ride)
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if ride.UserID != user.UserID {
		return nil, apperrors.Here(apperrors.UnauthorizedRideAccess)
	}

	if ride.QouteID != in.ID {
		return nil, apperrors.Here(apperrors.RideNotFound)
	}

	rideID, err := h.Store.CreateRide(ctx, db.CreateRideParams{
		CustomerID:             user.UserID,
		Fare:                   ride.Fare,
		OriginLatitude:         ride.Origin.Latitude,
		OriginLongitude:        ride.Origin.Longitude,
		DestinationLatitude:    ride.Destination.Latitude,
		DestinationLongitude:   ride.Destination.Longitude,
		EstimatedTimeOfArrival: ride.ETA,
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}

	err = h.Redis.Set(ctx, userActiveRideKey(user.UserID), rideID, 0).Err()
	if err != nil {
		return nil, apperrors.Here(err)
	}

	err = publishRideDispatch(ctx, h.Logger, h.Broker, RideDispatchEvent{
		RideID:      rideID,
		UserID:      user.UserID,
		Origin:      ride.Origin,
		Destination: ride.Destination,
		Fare:        ride.Fare,
		ETA:         ride.ETA,
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, ConfirmRideResponse{
		RideID: rideID,
		Status: "requested",
		Fare:   ride.Fare,
		ETA:    ride.ETA,
	}, "ride confirmed successfully"), nil
}

func (h *Handler) AcceptRide(ctx context.Context, in *AcceptRideInput, user *auth.UserAccessData) (*network.BaseResponse[RideStatusResponse], error) {
	locked, err := acquireRideLockWait(ctx, h.Redis, in.ID)
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if !locked {
		return nil, apperrors.Here(apperrors.RideBusy)
	}
	defer releaseRideLock(h.Redis, in.ID)

	ride, err := h.Store.GetRide(ctx, in.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.RideNotFound)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}
	switch ride.Status {
	case "requested":
	case "driver_assigned", "driver_arrived", "in_progress":
		return nil, apperrors.Here(apperrors.RideAlreadyAccepted)
	case "cancelled":
		return nil, apperrors.Here(apperrors.RideAlreadyCancelled)
	case "completed":
		return nil, apperrors.Here(apperrors.RideAlreadyCompleted)
	case "no_drivers":
		return nil, apperrors.Here(apperrors.InvalidRideStatus)
	default:
		return nil, apperrors.Here(apperrors.InvalidRideStatus)
	}

	driverID := strconv.FormatInt(user.UserID, 10)
	isCandidate, err := h.Redis.SIsMember(ctx, rideCandidatesKey(in.ID), driverID).Result()
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if !isCandidate {
		return nil, apperrors.Here(apperrors.NotRideCandidate)
	}

	onRide, err := h.Redis.HExists(ctx, drivers.DriverOnRideKey, driverID).Result()
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if onRide {
		return nil, apperrors.Here(apperrors.DriverAlreadyOnRide)
	}

	location, err := h.driverLocation(ctx, driverID)
	if err != nil {
		return nil, err
	}
	origin := geo.Location{
		Latitude:  ride.OriginLatitude,
		Longitude: ride.OriginLongitude,
	}
	acceptRadius := float64(acceptMaxDistanceMeters)
	searchState, searching, err := loadRideSearchState(ctx, h.Redis, in.ID)
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if searching {
		acceptRadius = searchState.acceptRadiusMeters()
	}
	if geo.DistanceMeters(location, origin) > acceptRadius {
		return nil, apperrors.Here(apperrors.DriverTooFarFromOrigin)
	}

	claimed, err := h.Redis.HSetNX(ctx, drivers.DriverOnRideKey, driverID, in.ID).Result()
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if !claimed {
		return nil, apperrors.Here(apperrors.DriverAlreadyOnRide)
	}

	assigned, err := h.Store.AssignRideDriver(ctx, db.AssignRideDriverParams{
		RideID:   in.ID,
		DriverID: &user.UserID,
	})
	if err != nil {
		_ = h.Redis.HDel(ctx, drivers.DriverOnRideKey, driverID).Err()
		return nil, apperrors.Here(err)
	}
	if assigned == 0 {
		_ = h.Redis.HDel(ctx, drivers.DriverOnRideKey, driverID).Err()
		return nil, apperrors.Here(apperrors.RideAlreadyAccepted)
	}

	cell, err := geo.H3Cell(location)
	if err == nil {
		if err := h.Redis.SRem(ctx, drivers.DriverCellKey(cell), driverID).Err(); err != nil {
			zerolog.Ctx(ctx).Warn().Err(err).Int64("driver_id", user.UserID).Msg("failed to remove driver from available cell")
		}
	}
	if err := h.Redis.Del(ctx, rideCandidatesKey(in.ID), rideSearchKey(in.ID)).Err(); err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Int64("ride_id", in.ID).Msg("failed to clear ride candidates")
	}

	return network.NewSuccessResponse(http.StatusOK, RideStatusResponse{
		RideID: in.ID,
		Status: "driver_assigned",
	}, "ride accepted successfully"), nil
}

func (h *Handler) CompleteRide(ctx context.Context, in *CompleteRideInput, user *auth.UserAccessData) (*network.BaseResponse[RideStatusResponse], error) {
	ride, err := h.Store.GetRide(ctx, in.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.RideNotFound)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if ride.DriverID == nil {
		return nil, apperrors.Here(apperrors.RideNotAssigned)
	}
	if *ride.DriverID != user.UserID {
		return nil, apperrors.Here(apperrors.UnauthorizedRideAccess)
	}
	switch ride.Status {
	case "completed":
		return nil, apperrors.Here(apperrors.RideAlreadyCompleted)
	case "cancelled":
		return nil, apperrors.Here(apperrors.RideAlreadyCancelled)
	case "requested":
		return nil, apperrors.Here(apperrors.InvalidRideStatus)
	}

	driverID := strconv.FormatInt(user.UserID, 10)
	location, err := h.driverLocation(ctx, driverID)
	if err != nil {
		return nil, err
	}
	destination := geo.Location{
		Latitude:  ride.DestinationLatitude,
		Longitude: ride.DestinationLongitude,
	}
	if geo.DistanceMeters(location, destination) > completionMaxDistanceMeters {
		return nil, apperrors.Here(apperrors.DriverTooFarFromDestination)
	}

	updated, err := h.Store.CompleteRide(ctx, db.CompleteRideParams{
		ID:       in.ID,
		DriverID: &user.UserID,
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if updated == 0 {
		return nil, apperrors.Here(apperrors.InvalidRideStatus)
	}

	h.releaseRide(ctx, ride.CustomerID, ride.DriverID)

	return network.NewSuccessResponse(http.StatusOK, RideStatusResponse{
		RideID: in.ID,
		Status: "completed",
	}, "ride completed successfully"), nil
}

func (h *Handler) GetRideStatus(ctx context.Context, in *GetRideInput, user *auth.UserAccessData) (*network.BaseResponse[RideStatusResponse], error) {
	ride, err := h.Store.GetRide(ctx, in.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.RideNotFound)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}

	isCustomer := ride.CustomerID == user.UserID
	isDriver := ride.DriverID != nil && *ride.DriverID == user.UserID
	if !isCustomer && !isDriver {
		return nil, apperrors.Here(apperrors.UnauthorizedRideAccess)
	}

	return network.NewSuccessResponse(http.StatusOK, RideStatusResponse{
		RideID: in.ID,
		Status: ride.Status,
	}, "ride status retrieved successfully"), nil
}

func (h *Handler) CancelRide(ctx context.Context, in *CancelRideInput, user *auth.UserAccessData) (*network.BaseResponse[RideStatusResponse], error) {
	locked, err := acquireRideLockWait(ctx, h.Redis, in.ID)
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if !locked {
		return nil, apperrors.Here(apperrors.RideBusy)
	}
	defer releaseRideLock(h.Redis, in.ID)

	ride, err := h.Store.GetRide(ctx, in.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.Here(apperrors.RideNotFound)
	}
	if err != nil {
		return nil, apperrors.Here(err)
	}

	isCustomer := ride.CustomerID == user.UserID
	isDriver := ride.DriverID != nil && *ride.DriverID == user.UserID
	if !isCustomer && !isDriver {
		return nil, apperrors.Here(apperrors.UnauthorizedRideAccess)
	}

	switch ride.Status {
	case "cancelled":
		return nil, apperrors.Here(apperrors.RideAlreadyCancelled)
	case "completed":
		return nil, apperrors.Here(apperrors.RideAlreadyCompleted)
	}

	var reason *string
	if in.Reason != "" {
		reason = &in.Reason
	}

	updated, err := h.Store.CancelRide(ctx, db.CancelRideParams{
		ID:                 in.ID,
		CancelledBy:        &user.UserID,
		CancellationReason: reason,
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}
	if updated == 0 {
		return nil, apperrors.Here(apperrors.InvalidRideStatus)
	}

	h.releaseRide(ctx, ride.CustomerID, ride.DriverID)
	if err := h.Redis.Del(ctx, rideCandidatesKey(in.ID), rideSearchKey(in.ID)).Err(); err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Int64("ride_id", in.ID).Msg("failed to clear ride search state")
	}

	return network.NewSuccessResponse(http.StatusOK, RideStatusResponse{
		RideID: in.ID,
		Status: "cancelled",
	}, "ride cancelled successfully"), nil
}

func (h *Handler) driverLocation(ctx context.Context, driverID string) (geo.Location, error) {
	raw, err := h.Redis.Get(ctx, drivers.DriverLocationKey(driverID)).Result()
	if errors.Is(err, redis.Nil) {
		return geo.Location{}, apperrors.Here(apperrors.DriverLocationUnavailable)
	}
	if err != nil {
		return geo.Location{}, apperrors.Here(err)
	}

	var location geo.Location
	if err := json.Unmarshal([]byte(raw), &location); err != nil {
		return geo.Location{}, apperrors.Here(err)
	}
	if !location.Valid() {
		return geo.Location{}, apperrors.Here(apperrors.InvalidLocation)
	}
	return location, nil
}

func (h *Handler) releaseRide(ctx context.Context, customerID int64, driverID *int64) {
	if err := h.Redis.Del(ctx, userActiveRideKey(customerID)).Err(); err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Int64("customer_id", customerID).Msg("failed to clear active ride")
	}
	if driverID == nil {
		return
	}

	id := strconv.FormatInt(*driverID, 10)
	if err := h.Redis.HDel(ctx, drivers.DriverOnRideKey, id).Err(); err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Int64("driver_id", *driverID).Msg("failed to clear driver active ride")
	}
	if err := h.Redis.Del(ctx, drivers.DriverLocationKey(id)).Err(); err != nil {
		zerolog.Ctx(ctx).Warn().Err(err).Int64("driver_id", *driverID).Msg("failed to clear driver location")
	}
}
