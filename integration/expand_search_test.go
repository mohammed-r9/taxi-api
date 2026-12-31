//go:build integration

package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/require"
)

func (a *testApp) getRideStatus(t *testing.T, token string, rideID int64) apiResponse[rideStatusData] {
	t.Helper()
	return doJSON[rideStatusData](t, http.MethodGet, fmt.Sprintf("%s/api/v1/rides/%d", a.baseURL, rideID), token, nil)
}

func publishExpansion(t *testing.T, app *testApp, rideID int64) {
	t.Helper()
	payload, err := json.Marshal(map[string]int64{"ride_id": rideID})
	require.NoError(t, err)
	_, err = app.broker.PublishJS(
		context.Background(),
		"ride.dispatch.expand",
		payload,
		jetstream.WithExpectStream("RIDES"),
		jetstream.WithMsgID(fmt.Sprintf("test-expand-%d-%d", rideID, time.Now().UnixNano())),
	)
	require.NoError(t, err)
}

func updateSearchState(t *testing.T, app *testApp, rideID int64, mutate func(map[string]any)) {
	t.Helper()
	ctx := context.Background()
	key := fmt.Sprintf("ride:search:%d", rideID)
	raw, err := app.redis.Get(ctx, key).Result()
	require.NoError(t, err)

	var state map[string]any
	require.NoError(t, json.Unmarshal([]byte(raw), &state))
	mutate(state)

	data, err := json.Marshal(state)
	require.NoError(t, err)
	require.NoError(t, app.redis.Set(ctx, key, data, 2*time.Minute).Err())
}

func TestExpandSearchFindsLaterDriver(t *testing.T) {
	app := newTestApp(t)
	ctx := context.Background()

	origin := geo.Location{Latitude: 33.3152, Longitude: 44.3661}
	destination := geo.Location{Latitude: 33.32, Longitude: 44.37}
	farDriverLocation := geo.Location{Latitude: 33.3452, Longitude: 44.3661}

	driverID, driverToken := app.register(t, "driver")
	res := app.updateLocation(t, driverToken, farDriverLocation)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	conn := dialDriverWS(t, app, driverToken)

	customerID, customerToken := app.register(t, "customer")
	quote := app.requestRide(t, customerToken, origin, destination)
	rideID := app.confirmRide(t, customerToken, quote.QuoteID)

	require.Eventually(t, func() bool {
		exists, err := app.redis.Exists(ctx, fmt.Sprintf("ride:search:%d", rideID)).Result()
		return err == nil && exists == 1
	}, 5*time.Second, 50*time.Millisecond)

	driverKey := strconv.FormatInt(driverID, 10)
	require.Eventually(t, func() bool {
		members, err := app.rawCandidateIDs(rideID)
		return err == nil && len(members) == 0
	}, 2*time.Second, 50*time.Millisecond)

	updateSearchState(t, app, rideID, func(state map[string]any) {
		state["next_expansion_at"] = time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
	})
	publishExpansion(t, app, rideID)

	offer := readRideOffer(t, conn)
	require.Equal(t, rideID, offer.RideID)
	require.Equal(t, customerID, offer.UserID)

	require.Eventually(t, func() bool {
		exists, err := app.redis.SIsMember(ctx, fmt.Sprintf("ride:candidates:%d", rideID), driverKey).Result()
		return err == nil && exists
	}, 5*time.Second, 50*time.Millisecond)

	accepted := app.acceptRide(t, driverToken, rideID)
	require.Equal(t, http.StatusOK, accepted.StatusCode, accepted.Message)
	require.Equal(t, "driver_assigned", accepted.Data.Status)

	searchExists, err := app.redis.Exists(ctx, fmt.Sprintf("ride:search:%d", rideID)).Result()
	require.NoError(t, err)
	require.Zero(t, searchExists)

	candidatesExists, err := app.redis.Exists(ctx, fmt.Sprintf("ride:candidates:%d", rideID)).Result()
	require.NoError(t, err)
	require.Zero(t, candidatesExists)

	publishExpansion(t, app, rideID)
	time.Sleep(300 * time.Millisecond)
	candidatesExists, err = app.redis.Exists(ctx, fmt.Sprintf("ride:candidates:%d", rideID)).Result()
	require.NoError(t, err)
	require.Zero(t, candidatesExists)

	statusRes := app.getRideStatus(t, customerToken, rideID)
	require.Equal(t, http.StatusOK, statusRes.StatusCode, statusRes.Message)
	require.Equal(t, "driver_assigned", statusRes.Data.Status)
}

func TestSearchExpiresWithNoDrivers(t *testing.T) {
	app := newTestApp(t)
	ctx := context.Background()

	origin := geo.Location{Latitude: 33.3152, Longitude: 44.3661}
	destination := geo.Location{Latitude: 33.32, Longitude: 44.37}

	customerID, customerToken := app.register(t, "customer")
	quote := app.requestRide(t, customerToken, origin, destination)
	rideID := app.confirmRide(t, customerToken, quote.QuoteID)

	require.Eventually(t, func() bool {
		exists, err := app.redis.Exists(ctx, fmt.Sprintf("ride:search:%d", rideID)).Result()
		return err == nil && exists == 1
	}, 5*time.Second, 50*time.Millisecond)

	updateSearchState(t, app, rideID, func(state map[string]any) {
		state["round"] = 4
		state["next_expansion_at"] = time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano)
	})
	publishExpansion(t, app, rideID)

	require.Eventually(t, func() bool {
		status, _, _, _ := app.rideStatus(t, rideID)
		return status == "no_drivers"
	}, 5*time.Second, 50*time.Millisecond)

	for _, key := range []string{
		fmt.Sprintf("ride:search:%d", rideID),
		fmt.Sprintf("ride:candidates:%d", rideID),
		fmt.Sprintf("user:active_ride:%d", customerID),
	} {
		exists, err := app.redis.Exists(ctx, key).Result()
		require.NoError(t, err)
		require.Zero(t, exists, key)
	}

	statusRes := app.getRideStatus(t, customerToken, rideID)
	require.Equal(t, http.StatusOK, statusRes.StatusCode, statusRes.Message)
	require.Equal(t, "no_drivers", statusRes.Data.Status)
}
