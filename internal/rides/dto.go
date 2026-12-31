package rides

import (
	"time"

	"github.com/mohammed-r9/taxi-api/internal/geo"
)

type RideQoute struct {
	UserID      int64        `json:"user_id"`
	QouteID     string       `json:"qoute_id"`
	Origin      geo.Location `json:"origin"`
	Destination geo.Location `json:"destination"`
	Fare        float64      `json:"fare"`
	CreatedAt   time.Time    `json:"created_at"`
	ETA         time.Time    `json:"eta"`
}

type RequestRideInput struct {
	Origin      geo.Location `json:"origin"`
	Destination geo.Location `json:"destination"`
}

type ConfirmRideInput struct {
	ID string `param:"id" validate:"required,uuid" format:"uuid"`
}

type ConfirmRideResponse struct {
	RideID int64     `json:"ride_id"`
	Status string    `json:"status"`
	Fare   float64   `json:"fare"`
	ETA    time.Time `json:"eta"`
}

type RequestRideResponse struct {
	QouteID string    `json:"qoute_id"`
	Fare    float64   `json:"fare"`
	ETA     time.Time `json:"eta"`
}

type GetRideInput struct {
	ID int64 `param:"id" validate:"required,min=1"`
}

type AcceptRideInput struct {
	ID int64 `param:"id" validate:"required,min=1"`
}

type CompleteRideInput struct {
	ID int64 `param:"id" validate:"required,min=1"`
}

type CancelRideInput struct {
	ID     int64  `param:"id" validate:"required,min=1"`
	Reason string `json:"reason" validate:"omitempty,max=500"`
}

type RideStatusResponse struct {
	RideID int64  `json:"ride_id"`
	Status string `json:"status"`
}
