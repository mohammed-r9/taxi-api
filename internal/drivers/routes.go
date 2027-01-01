package drivers

import (
	"net/http"
	"time"

	"github.com/mohammed-r9/taxi-api/internal/network"
)

func Register(api *network.Api, deps Deps) {
	h := New(deps)
	mw := deps.Middleware

	api.HandleAuthed(http.MethodPost, "/api/v1/drivers/me/location", network.Route{
		ID:      "updateDriverLocation",
		Summary: "Update Driver Location",
		Tag:     "Drivers",
		Status:  http.StatusOK,
	}, h.UpdateLocation, mw.Auth(true, "driver.location.update"))

	api.HandleAuthed(http.MethodPost, "/api/v1/drivers/ws-ticket", network.Route{
		ID:      "createDriverWSTicket",
		Summary: "Create Driver WebSocket Ticket",
		Tag:     "Drivers",
		Status:  http.StatusOK,
	}, h.CreateWSTicket, mw.Auth(true, "driver.notifications.read"), mw.RateLimit(network.Policy{
		Attempts: 10,
		Window:   time.Minute,
	}, network.RateLimitByUserID))

	api.HandleRaw[ConnectWSInput, struct{}](http.MethodGet, "/api/v1/drivers/ws", network.Route{
		ID:      "connectDriverWebSocket",
		Summary: "Connect Driver WebSocket",
		Tag:     "Drivers",
		Status:  http.StatusSwitchingProtocols,
	}, h.ConnectWS)
}
