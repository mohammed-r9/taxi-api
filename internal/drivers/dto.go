package drivers

import (
	"github.com/mohammed-r9/taxi-api/internal/geo"
)

type UpdateLocationInput struct {
	Location geo.Location `json:"location"`
}

type WSTicketResponse struct {
	Ticket string `json:"ticket"`
}

type ConnectWSInput struct {
	Ticket string `query:"ticket" validate:"required" description:"one-time websocket ticket"`
}
