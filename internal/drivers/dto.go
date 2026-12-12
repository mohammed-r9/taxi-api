package drivers

import (
	"github.com/mohammed-r9/taxi-api/internal/geo"
)

type UpdateLocationInput struct {
	Location geo.Location `json:"location"`
}
