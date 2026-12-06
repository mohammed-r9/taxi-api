package rides

import (
	"context"

	"github.com/mohammed-r9/taxi-api/internal/geo"
)

func CalculateFare(ctx context.Context, origin, destination geo.Location) (float64, error) {
	return 10, nil
}
