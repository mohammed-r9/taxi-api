package geo

import "math"

type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

func (l Location) Valid() bool {
	return !math.IsNaN(l.Latitude) &&
		!math.IsInf(l.Latitude, 0) &&
		l.Latitude >= -90 &&
		l.Latitude <= 90 &&
		!math.IsNaN(l.Longitude) &&
		!math.IsInf(l.Longitude, 0) &&
		l.Longitude >= -180 &&
		l.Longitude <= 180
}
