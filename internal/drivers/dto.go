package drivers

import (
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/mohammed-r9/taxi-api/internal/network"
)

type UpdateLocationInput struct {
	Location geo.Location `json:"location"`
}

type UpdateLocationOutput = network.ResponseOutput[struct{}]
