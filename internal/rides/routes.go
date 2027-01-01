package rides

import (
	"net/http"
	"time"

	"github.com/mohammed-r9/taxi-api/internal/network"
)

func Register(api *network.Api, deps Deps) {
	handler := New(deps)
	mw := deps.Middleware

	api.HandleAuthed(http.MethodPost, "/api/v1/rides/request", network.Route{
		ID:      "RideRequest",
		Summary: "Request A Ride",
		Tag:     "Rides",
		Status:  http.StatusOK,
	}, handler.RequestRide,
		mw.Auth(true, "ride.create"),
		mw.RateLimit(network.Policy{
			Attempts: 5,
			Window:   2 * time.Minute,
		}, network.RateLimitByUserID))

	api.HandleAuthed(http.MethodPost, "/api/v1/api/rides/:id", network.Route{
		ID:      "RideConfirm",
		Summary: "Confirm A Ride",
		Tag:     "Rides",
		Status:  http.StatusOK,
	}, handler.ConfirmRide,
		mw.Auth(true, "ride.create"))

	api.HandleAuthed(http.MethodGet, "/api/v1/rides/:id", network.Route{
		ID:      "RideStatus",
		Summary: "Get Ride Status",
		Tag:     "Rides",
		Status:  http.StatusOK,
	}, handler.GetRideStatus,
		mw.Auth(true, "ride.read"))

	api.HandleAuthed(http.MethodPatch, "/api/v1/rides/:id/accept", network.Route{
		ID:      "RideAccept",
		Summary: "Accept A Ride",
		Tag:     "Rides",
		Status:  http.StatusOK,
	}, handler.AcceptRide,
		mw.Auth(true, "ride.accept"))

	api.HandleAuthed(http.MethodPatch, "/api/v1/rides/:id/complete", network.Route{
		ID:      "RideComplete",
		Summary: "Complete A Ride",
		Tag:     "Rides",
		Status:  http.StatusOK,
	}, handler.CompleteRide,
		mw.Auth(true, "ride.complete"))

	api.HandleAuthed(http.MethodPatch, "/api/v1/rides/:id/cancel", network.Route{
		ID:      "RideCancel",
		Summary: "Cancel A Ride",
		Tag:     "Rides",
		Status:  http.StatusOK,
	}, handler.CancelRide,
		mw.Auth(true, "ride.cancel"))
}
