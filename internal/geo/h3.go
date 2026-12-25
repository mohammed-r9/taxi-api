package geo

import "github.com/uber/h3-go/v4"

// about 0.46 km hexagons
const H3Resolution = 8

// returns the hexagon containing l
func H3Cell(l Location) (h3.Cell, error) {
	return h3.LatLngToCell(h3.NewLatLng(l.Latitude, l.Longitude), H3Resolution)
}

// returns great-circle distance in meters
func DistanceMeters(a, b Location) float64 {
	return h3.GreatCircleDistanceM(
		h3.NewLatLng(a.Latitude, a.Longitude),
		h3.NewLatLng(b.Latitude, b.Longitude),
	)
}
