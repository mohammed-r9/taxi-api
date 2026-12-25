//go:build integration

package integration_test

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/mohammed-r9/taxi-api/internal/drivers"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/stretchr/testify/require"
)

type testDriver struct {
	id    int64
	token string
	conn  *websocket.Conn
}

func dialDriverWS(t *testing.T, app *testApp, token string) *websocket.Conn {
	t.Helper()
	ticket := app.createWSTicket(t, token)
	conn, _, err := websocket.DefaultDialer.Dial(wsURL(app.baseURL, ticket), nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func readRideOffer(t *testing.T, conn *websocket.Conn) drivers.RideOffer {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
	var offer drivers.RideOffer
	require.NoError(t, conn.ReadJSON(&offer))
	return offer
}

func TestRideLifecycle(t *testing.T) {
	scenario := startScenario(t, "Ride lifecycle with multiple drivers")
	app := newTestApp(t)
	ctx := context.Background()

	customerID, customerToken := app.register(t, "customer")
	scenario.event("customer", "user registered", fmt.Sprintf("customer_id=%d", customerID))

	origin := geo.Location{Latitude: 33.3152, Longitude: 44.3661}
	destination := geo.Location{Latitude: 33.32, Longitude: 44.37}

	testDrivers := make([]testDriver, 0, 3)
	for i := 1; i <= 3; i++ {
		driverID, driverToken := app.register(t, "driver")
		scenario.event("driver", "user registered", fmt.Sprintf("driver_id=%d", driverID))

		res := app.updateLocation(t, driverToken, origin)
		require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
		scenario.event("driver", "location updated", fmt.Sprintf("driver_id=%d latitude=%.4f longitude=%.4f location=ride_origin", driverID, origin.Latitude, origin.Longitude))

		conn := dialDriverWS(t, app, driverToken)
		scenario.event("driver", "websocket connected", fmt.Sprintf("driver_id=%d", driverID))

		testDrivers = append(testDrivers, testDriver{id: driverID, token: driverToken, conn: conn})
	}

	quote := app.requestRide(t, customerToken, origin, destination)
	scenario.event("customer", "ride requested", fmt.Sprintf("customer_id=%d qoute_id=%s", customerID, quote.QuoteID))
	rideID := app.confirmRide(t, customerToken, quote.QuoteID)
	scenario.event("customer", "ride confirmed", fmt.Sprintf("ride_id=%d", rideID))

	for _, driver := range testDrivers {
		offer := readRideOffer(t, driver.conn)
		require.Equal(t, rideID, offer.RideID)
		require.Equal(t, customerID, offer.UserID)
		scenario.event("driver", "ride offer received", fmt.Sprintf("driver_id=%d ride_id=%d", driver.id, offer.RideID))
	}

	candidateIDs := app.candidateIDs(t, rideID)
	require.ElementsMatch(t, []int64{testDrivers[0].id, testDrivers[1].id, testDrivers[2].id}, candidateIDs)
	scenario.event("dispatcher", "ride dispatched to candidates", fmt.Sprintf("customer_id=%d ride_id=%d driver_ids=%s", customerID, rideID, formatIDs(candidateIDs)))

	assignedDriver := testDrivers[0]
	accepted := app.acceptRide(t, assignedDriver.token, rideID)
	require.Equal(t, http.StatusOK, accepted.StatusCode, accepted.Message)
	require.Equal(t, "driver_assigned", accepted.Data.Status)
	scenario.event("driver", "ride accepted", fmt.Sprintf("driver_id=%d ride_id=%d status=%s", assignedDriver.id, rideID, accepted.Data.Status))

	status, assignedDriverID, _, _ := app.rideStatus(t, rideID)
	require.Equal(t, "driver_assigned", status)
	require.NotNil(t, assignedDriverID)
	require.Equal(t, assignedDriver.id, *assignedDriverID)

	driverKey := strconv.FormatInt(assignedDriver.id, 10)
	onRide, err := app.redis.HExists(ctx, drivers.DriverOnRideKey, driverKey).Result()
	require.NoError(t, err)
	require.True(t, onRide)

	farComplete := app.completeRide(t, assignedDriver.token, rideID)
	require.Equal(t, http.StatusConflict, farComplete.StatusCode)
	require.Equal(t, "DRIVER_TOO_FAR_FROM_DESTINATION", farComplete.Code)
	scenario.event("driver", "ride completion rejected (too far from destination)", fmt.Sprintf(
		"driver_id=%d ride_id=%d status=%d code=%s distance_m=%.0f max_m=%d",
		assignedDriver.id, rideID, farComplete.StatusCode, farComplete.Code,
		geo.DistanceMeters(origin, destination), 100,
	))

	res := app.updateLocation(t, assignedDriver.token, destination)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	scenario.event("driver", "location updated", fmt.Sprintf("driver_id=%d latitude=%.4f longitude=%.4f location=ride_destination", assignedDriver.id, destination.Latitude, destination.Longitude))

	completed := app.completeRide(t, assignedDriver.token, rideID)
	require.Equal(t, http.StatusOK, completed.StatusCode, completed.Message)
	require.Equal(t, "completed", completed.Data.Status)
	scenario.event("driver", "ride completed", fmt.Sprintf("driver_id=%d ride_id=%d status=%s", assignedDriver.id, rideID, completed.Data.Status))

	status, _, _, _ = app.rideStatus(t, rideID)
	require.Equal(t, "completed", status)

	onRide, err = app.redis.HExists(ctx, drivers.DriverOnRideKey, driverKey).Result()
	require.NoError(t, err)
	require.False(t, onRide)

	activeRide, err := app.redis.Exists(ctx, fmt.Sprintf("user:active_ride:%d", customerID)).Result()
	require.NoError(t, err)
	require.Zero(t, activeRide)

	location, err := app.redis.Exists(ctx, drivers.DriverLocationKey(driverKey)).Result()
	require.NoError(t, err)
	require.Zero(t, location)
}

func TestConcurrentAcceptAndBusyExclusion(t *testing.T) {
	scenario := startScenario(t, "Concurrent accept and busy driver exclusion")
	app := newTestApp(t)
	ctx := context.Background()

	origin := geo.Location{Latitude: 33.3152, Longitude: 44.3661}
	destination := geo.Location{Latitude: 33.32, Longitude: 44.37}

	testDrivers := make([]testDriver, 0, 3)
	for i := 1; i <= 3; i++ {
		driverID, driverToken := app.register(t, "driver")
		scenario.event("driver", "user registered", fmt.Sprintf("driver_id=%d", driverID))

		res := app.updateLocation(t, driverToken, origin)
		require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
		conn := dialDriverWS(t, app, driverToken)
		scenario.event("driver", "websocket connected", fmt.Sprintf("driver_id=%d", driverID))

		testDrivers = append(testDrivers, testDriver{id: driverID, token: driverToken, conn: conn})
	}

	customer1ID, customer1Token := app.register(t, "customer")
	scenario.event("customer", "user registered", fmt.Sprintf("customer_id=%d", customer1ID))
	customer2ID, customer2Token := app.register(t, "customer")
	scenario.event("customer", "user registered", fmt.Sprintf("customer_id=%d", customer2ID))

	quote1 := app.requestRide(t, customer1Token, origin, destination)
	scenario.event("customer", "ride requested", fmt.Sprintf("customer_id=%d qoute_id=%s", customer1ID, quote1.QuoteID))
	rideID1 := app.confirmRide(t, customer1Token, quote1.QuoteID)
	scenario.event("customer", "ride confirmed", fmt.Sprintf("ride_id=%d", rideID1))

	for _, driver := range testDrivers {
		offer := readRideOffer(t, driver.conn)
		require.Equal(t, rideID1, offer.RideID)
	}
	scenario.event("dispatcher", "ride dispatched to candidates", fmt.Sprintf(
		"customer_id=%d ride_id=%d driver_ids=%s", customer1ID, rideID1, formatIDs(app.candidateIDs(t, rideID1)),
	))

	type acceptResult struct {
		driver testDriver
		resp   apiResponse[rideStatusData]
		err    error
	}

	start := make(chan struct{})
	results := make(chan acceptResult, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(driver testDriver) {
			defer wg.Done()
			<-start
			resp, err := doJSONRequest[rideStatusData](
				http.MethodPatch,
				fmt.Sprintf("%s/api/v1/rides/%d/accept", app.baseURL, rideID1),
				driver.token,
				nil,
			)
			results <- acceptResult{driver: driver, resp: resp, err: err}
		}(testDrivers[i])
	}
	close(start)
	wg.Wait()
	close(results)

	var winner testDriver
	winnerCount := 0
	for result := range results {
		require.NoError(t, result.err)
		scenario.event("driver", "concurrent accept finished", fmt.Sprintf(
			"driver_id=%d ride_id=%d status=%d response_code=%s", result.driver.id, rideID1, result.resp.StatusCode, result.resp.Code,
		))
		if result.resp.StatusCode == http.StatusOK {
			winnerCount++
			winner = result.driver
			require.Equal(t, "driver_assigned", result.resp.Data.Status)
			continue
		}
		require.Contains(t, []int{http.StatusConflict, http.StatusForbidden}, result.resp.StatusCode)
		require.Contains(t, []string{"RIDE_ALREADY_ACCEPTED", "NOT_RIDE_CANDIDATE"}, result.resp.Code)
	}
	require.Equal(t, 1, winnerCount)

	status, assignedDriverID, _, _ := app.rideStatus(t, rideID1)
	require.Equal(t, "driver_assigned", status)
	require.NotNil(t, assignedDriverID)
	require.Equal(t, winner.id, *assignedDriverID)

	for _, driver := range testDrivers {
		onRide, err := app.redis.HExists(ctx, drivers.DriverOnRideKey, strconv.FormatInt(driver.id, 10)).Result()
		require.NoError(t, err)
		require.Equal(t, driver.id == winner.id, onRide)
	}

	quote2 := app.requestRide(t, customer2Token, origin, destination)
	scenario.event("customer", "ride requested", fmt.Sprintf("customer_id=%d qoute_id=%s", customer2ID, quote2.QuoteID))
	rideID2 := app.confirmRide(t, customer2Token, quote2.QuoteID)
	scenario.event("customer", "ride confirmed", fmt.Sprintf("ride_id=%d", rideID2))

	var candidates2 []int64
	require.Eventually(t, func() bool {
		ids, err := app.rawCandidateIDs(rideID2)
		if err != nil || len(ids) != 2 {
			return false
		}
		candidates2 = ids
		return true
	}, 5*time.Second, 100*time.Millisecond)
	require.NotContains(t, candidates2, winner.id)
	scenario.event("dispatcher", "ride dispatched to candidates", fmt.Sprintf(
		"customer_id=%d ride_id=%d driver_ids=%s excluded_busy_driver_id=%d",
		customer2ID, rideID2, formatIDs(candidates2), winner.id,
	))

	remaining := make([]testDriver, 0, 2)
	for _, driver := range testDrivers {
		if driver.id == winner.id {
			continue
		}
		offer := readRideOffer(t, driver.conn)
		require.Equal(t, rideID2, offer.RideID)
		scenario.event("driver", "ride offer received", fmt.Sprintf("driver_id=%d ride_id=%d", driver.id, offer.RideID))
		remaining = append(remaining, driver)
	}
	require.Len(t, remaining, 2)

	accepted2 := app.acceptRide(t, remaining[0].token, rideID2)
	require.Equal(t, http.StatusOK, accepted2.StatusCode, accepted2.Message)
	scenario.event("driver", "ride accepted", fmt.Sprintf("driver_id=%d ride_id=%d status=%s", remaining[0].id, rideID2, accepted2.Data.Status))
}

func TestAcceptRejectsFarDriver(t *testing.T) {
	scenario := startScenario(t, "Accept rejects driver too far from origin")
	app := newTestApp(t)

	driverID, driverToken := app.register(t, "driver")
	scenario.event("driver", "user registered", fmt.Sprintf("driver_id=%d", driverID))
	customerID, customerToken := app.register(t, "customer")
	scenario.event("customer", "user registered", fmt.Sprintf("customer_id=%d", customerID))

	origin := geo.Location{Latitude: 33.3152, Longitude: 44.3661}
	destination := geo.Location{Latitude: 33.32, Longitude: 44.37}
	farLocation := geo.Location{Latitude: 33.5, Longitude: 44.6}

	res := app.updateLocation(t, driverToken, origin)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	scenario.event("driver", "location updated", fmt.Sprintf("driver_id=%d latitude=%.4f longitude=%.4f location=ride_origin", driverID, origin.Latitude, origin.Longitude))

	quote := app.requestRide(t, customerToken, origin, destination)
	scenario.event("customer", "ride requested", fmt.Sprintf("customer_id=%d qoute_id=%s", customerID, quote.QuoteID))
	rideID := app.confirmRide(t, customerToken, quote.QuoteID)
	scenario.event("customer", "ride confirmed", fmt.Sprintf("ride_id=%d", rideID))

	require.Eventually(t, func() bool {
		exists, err := app.redis.SIsMember(context.Background(), fmt.Sprintf("ride:candidates:%d", rideID), strconv.FormatInt(driverID, 10)).Result()
		return err == nil && exists
	}, 5*time.Second, 100*time.Millisecond)
	scenario.event("dispatcher", "ride dispatched to candidates", fmt.Sprintf("customer_id=%d ride_id=%d driver_ids=%s", customerID, rideID, formatIDs(app.candidateIDs(t, rideID))))

	res = app.updateLocation(t, driverToken, farLocation)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	scenario.event("driver", "location updated", fmt.Sprintf("driver_id=%d latitude=%.4f longitude=%.4f distance_from_ride_origin_m=%.0f", driverID, farLocation.Latitude, farLocation.Longitude, geo.DistanceMeters(farLocation, origin)))

	rejected := app.acceptRide(t, driverToken, rideID)
	require.Equal(t, http.StatusConflict, rejected.StatusCode)
	require.Equal(t, "DRIVER_TOO_FAR_FROM_ORIGIN", rejected.Code)
	scenario.event("driver", "ride acceptance rejected (too far from origin)", fmt.Sprintf(
		"driver_id=%d ride_id=%d status=%d code=%s distance_m=%.0f max_m=%d",
		driverID, rideID, rejected.StatusCode, rejected.Code,
		geo.DistanceMeters(farLocation, origin), 2500,
	))

	res = app.updateLocation(t, driverToken, origin)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	scenario.event("driver", "location updated", fmt.Sprintf("driver_id=%d latitude=%.4f longitude=%.4f location=ride_origin", driverID, origin.Latitude, origin.Longitude))

	accepted := app.acceptRide(t, driverToken, rideID)
	require.Equal(t, http.StatusOK, accepted.StatusCode, accepted.Message)
	scenario.event("driver", "ride accepted", fmt.Sprintf("driver_id=%d ride_id=%d status=%s", driverID, rideID, accepted.Data.Status))
}

func TestAcceptRequiresCandidate(t *testing.T) {
	scenario := startScenario(t, "Accept requires candidate")
	app := newTestApp(t)

	nearDriverID, nearDriverToken := app.register(t, "driver")
	scenario.event("driver", "user registered", fmt.Sprintf("driver_id=%d", nearDriverID))
	farDriverID, farDriverToken := app.register(t, "driver")
	scenario.event("driver", "user registered", fmt.Sprintf("driver_id=%d", farDriverID))
	customerID, customerToken := app.register(t, "customer")
	scenario.event("customer", "user registered", fmt.Sprintf("customer_id=%d", customerID))

	origin := geo.Location{Latitude: 33.3152, Longitude: 44.3661}
	destination := geo.Location{Latitude: 33.32, Longitude: 44.37}
	farLocation := geo.Location{Latitude: 33.5, Longitude: 44.6}

	res := app.updateLocation(t, nearDriverToken, origin)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	scenario.event("driver", "location updated", fmt.Sprintf("driver_id=%d latitude=%.4f longitude=%.4f", nearDriverID, origin.Latitude, origin.Longitude))
	res = app.updateLocation(t, farDriverToken, farLocation)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	scenario.event("driver", "location updated", fmt.Sprintf("driver_id=%d latitude=%.4f longitude=%.4f distance_from_ride_origin_m=%.0f", farDriverID, farLocation.Latitude, farLocation.Longitude, geo.DistanceMeters(farLocation, origin)))

	quote := app.requestRide(t, customerToken, origin, destination)
	scenario.event("customer", "ride requested", fmt.Sprintf("customer_id=%d qoute_id=%s", customerID, quote.QuoteID))
	rideID := app.confirmRide(t, customerToken, quote.QuoteID)
	scenario.event("customer", "ride confirmed", fmt.Sprintf("ride_id=%d", rideID))

	require.Eventually(t, func() bool {
		exists, err := app.redis.SIsMember(context.Background(), fmt.Sprintf("ride:candidates:%d", rideID), strconv.FormatInt(nearDriverID, 10)).Result()
		return err == nil && exists
	}, 5*time.Second, 100*time.Millisecond)
	scenario.event("dispatcher", "ride dispatched to candidates", fmt.Sprintf("customer_id=%d ride_id=%d driver_ids=%s", customerID, rideID, formatIDs(app.candidateIDs(t, rideID))))

	rejected := app.acceptRide(t, farDriverToken, rideID)
	require.Equal(t, http.StatusForbidden, rejected.StatusCode)
	require.Equal(t, "NOT_RIDE_CANDIDATE", rejected.Code)
	scenario.event("driver", "ride acceptance rejected (not candidate)", fmt.Sprintf("driver_id=%d ride_id=%d status=%d code=%s reason=driver_not_in_candidate_set", farDriverID, rideID, rejected.StatusCode, rejected.Code))

	accepted := app.acceptRide(t, nearDriverToken, rideID)
	require.Equal(t, http.StatusOK, accepted.StatusCode, accepted.Message)
	scenario.event("driver", "ride accepted", fmt.Sprintf("driver_id=%d ride_id=%d status=%s", nearDriverID, rideID, accepted.Data.Status))
}

func TestCancelRideReleasesDriver(t *testing.T) {
	scenario := startScenario(t, "Cancel ride releases driver")
	app := newTestApp(t)
	ctx := context.Background()

	driverID, driverToken := app.register(t, "driver")
	scenario.event("driver", "user registered", fmt.Sprintf("driver_id=%d", driverID))
	customerID, customerToken := app.register(t, "customer")
	scenario.event("customer", "user registered", fmt.Sprintf("customer_id=%d", customerID))

	origin := geo.Location{Latitude: 33.3152, Longitude: 44.3661}
	destination := geo.Location{Latitude: 33.32, Longitude: 44.37}

	res := app.updateLocation(t, driverToken, origin)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	scenario.event("driver", "location updated", fmt.Sprintf("driver_id=%d latitude=%.4f longitude=%.4f location=ride_origin", driverID, origin.Latitude, origin.Longitude))

	quote := app.requestRide(t, customerToken, origin, destination)
	scenario.event("customer", "ride requested", fmt.Sprintf("customer_id=%d qoute_id=%s", customerID, quote.QuoteID))
	rideID := app.confirmRide(t, customerToken, quote.QuoteID)
	scenario.event("customer", "ride confirmed", fmt.Sprintf("ride_id=%d", rideID))

	require.Eventually(t, func() bool {
		exists, err := app.redis.SIsMember(ctx, fmt.Sprintf("ride:candidates:%d", rideID), strconv.FormatInt(driverID, 10)).Result()
		return err == nil && exists
	}, 5*time.Second, 100*time.Millisecond)
	scenario.event("dispatcher", "ride dispatched to candidates", fmt.Sprintf("customer_id=%d ride_id=%d driver_ids=%s", customerID, rideID, formatIDs(app.candidateIDs(t, rideID))))

	accepted := app.acceptRide(t, driverToken, rideID)
	require.Equal(t, http.StatusOK, accepted.StatusCode, accepted.Message)
	scenario.event("driver", "ride accepted", fmt.Sprintf("driver_id=%d ride_id=%d status=%s", driverID, rideID, accepted.Data.Status))

	cancelled := app.cancelRide(t, customerToken, rideID, "changed plans")
	require.Equal(t, http.StatusOK, cancelled.StatusCode, cancelled.Message)
	require.Equal(t, "cancelled", cancelled.Data.Status)
	scenario.event("customer", "ride cancelled", fmt.Sprintf("customer_id=%d ride_id=%d status=%s reason=%s", customerID, rideID, cancelled.Data.Status, "changed plans"))

	status, _, cancelledBy, reason := app.rideStatus(t, rideID)
	require.Equal(t, "cancelled", status)
	require.NotNil(t, cancelledBy)
	require.Equal(t, customerID, *cancelledBy)
	require.NotNil(t, reason)
	require.Equal(t, "changed plans", *reason)

	onRide, err := app.redis.HExists(ctx, drivers.DriverOnRideKey, strconv.FormatInt(driverID, 10)).Result()
	require.NoError(t, err)
	require.False(t, onRide)

	activeRide, err := app.redis.Exists(ctx, fmt.Sprintf("user:active_ride:%d", customerID)).Result()
	require.NoError(t, err)
	require.Zero(t, activeRide)
}
