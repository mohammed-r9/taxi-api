package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"github.com/mohammed-r9/taxi-api/internal/apperrors"
)

func baseOSRM() string {
	return os.Getenv("BASE_OSRM_URL")
}

type RouteResponse struct {
	Code   string  `json:"code"`
	Routes []Route `json:"routes"`
}

type Route struct {
	Legs       []Leg   `json:"legs"`
	WeightName string  `json:"weight_name"`
	Weight     float64 `json:"weight"`
	Duration   float64 `json:"duration"`
	Distance   float64 `json:"distance"`
}

type Leg struct {
	Steps    []any   `json:"steps"`
	Weight   float64 `json:"weight"`
	Summary  string  `json:"summary"`
	Duration float64 `json:"duration"`
	Distance float64 `json:"distance"`
}

func CalculateRoute(ctx context.Context, origin Location, destination Location) (RouteResponse, error) {
	baseURL := baseOSRM()
	coords := fmt.Sprintf("%f,%f;%f,%f",
		origin.Longitude,
		origin.Latitude,
		destination.Longitude,
		destination.Latitude,
	)
	URL, err := url.JoinPath(baseURL, "route/v1/driving", coords)

	if err != nil {
		return RouteResponse{}, apperrors.Here(err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, URL, nil)
	if err != nil {
		return RouteResponse{}, apperrors.Here(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return RouteResponse{}, apperrors.Here(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return RouteResponse{}, apperrors.Here(fmt.Errorf("unexpected status code: %d", resp.StatusCode))
	}

	res := RouteResponse{}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return RouteResponse{}, apperrors.Here(err)
	}

	return res, nil
}
