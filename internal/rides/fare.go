package rides

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/geo"
)

const (
	BaseFare      = 1000.0
	FarePerKM     = 500.0
	FarePerMinute = 100.0
)

type FareQuote struct {
	Fare            float64
	ETA             time.Time
	DistanceMeters  float64
	DurationSeconds float64
}

func CalculateFare(ctx context.Context, osrm *geo.OSRMClient, origin, destination geo.Location) (FareQuote, error) {
	route, err := osrm.CalculateRoute(ctx, origin, destination)
	if err != nil {
		return FareQuote{}, apperrors.Here(err)
	}

	if route.Code != "Ok" || len(route.Routes) == 0 {
		return FareQuote{}, apperrors.Here(fmt.Errorf("no valid route found"))
	}

	r := route.Routes[0]
	distanceKM := r.Distance / 1000
	durationMinutes := r.Duration / 60

	fare := BaseFare +
		(distanceKM * FarePerKM) +
		(durationMinutes * FarePerMinute)

	return FareQuote{
		Fare:            math.Ceil(fare),
		ETA:             time.Now().UTC().Add(time.Duration(r.Duration) * time.Second),
		DistanceMeters:  r.Distance,
		DurationSeconds: r.Duration,
	}, nil
}
