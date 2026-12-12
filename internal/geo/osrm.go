package geo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/mohammed-r9/taxi-api/internal/apperrors"
)

type OSRMClient struct {
	baseURL string
	http    *http.Client
}

func NewOSRMClient(baseURL string, httpClient *http.Client) *OSRMClient {
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &OSRMClient{baseURL: baseURL, http: httpClient}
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

func (c *OSRMClient) CalculateRoute(ctx context.Context, origin Location, destination Location) (RouteResponse, error) {
	coords := fmt.Sprintf("%f,%f;%f,%f",
		origin.Longitude,
		origin.Latitude,
		destination.Longitude,
		destination.Latitude,
	)
	URL, err := url.JoinPath(c.baseURL, "route/v1/driving", coords)

	if err != nil {
		return RouteResponse{}, apperrors.Here(err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, URL, nil)
	if err != nil {
		return RouteResponse{}, apperrors.Here(err)
	}

	resp, err := c.http.Do(req)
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
