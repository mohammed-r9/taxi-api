package drivers

import (
	"net/http"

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
	}, h.UpdateLocation, mw.Auth("driver.location.update"))

	api.HandleAuthed(http.MethodPost, "/api/v1/drivers/ws-ticket", network.Route{
		ID:      "createDriverWSTicket",
		Summary: "Create Driver WebSocket Ticket",
		Tag:     "Drivers",
		Status:  http.StatusOK,
	}, h.CreateWSTicket, mw.Auth("driver.notifications.read"))

	api.Engine.Add(http.MethodGet, "/api/v1/drivers/ws", h.ConnectWS)
}
