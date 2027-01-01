//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"
	"github.com/mohammed-r9/taxi-api/broker"
	"github.com/mohammed-r9/taxi-api/db"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/drivers"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/mohammed-r9/taxi-api/internal/repository"
	"github.com/mohammed-r9/taxi-api/internal/router"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	tclog "github.com/testcontainers/testcontainers-go/log"
	natscontainer "github.com/testcontainers/testcontainers-go/modules/nats"
	pgcontainer "github.com/testcontainers/testcontainers-go/modules/postgres"
	rediscontainer "github.com/testcontainers/testcontainers-go/modules/redis"
)

var (
	testPool      *pgxpool.Pool
	testRedisAddr string
	testNATSURL   string
	userSeq       atomic.Int64
)

func TestMain(m *testing.M) {
	code, err := runMain(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}

func runMain(m *testing.M) (int, error) {
	os.Setenv("TESTCONTAINERS_RYUK_DISABLED", "true")
	tclog.SetDefault(tclog.NewNoopLogger())
	ctx := context.Background()

	pgCtr, err := pgcontainer.Run(ctx, "postgis/postgis:18-3.6",
		pgcontainer.WithDatabase("taxi_test"),
		pgcontainer.WithUsername("test"),
		pgcontainer.WithPassword("test"),
		pgcontainer.BasicWaitStrategies(),
	)
	if pgCtr != nil {
		defer func() { _ = pgCtr.Terminate(context.Background()) }()
	}
	if err != nil {
		return 0, fmt.Errorf("start postgres: %w", err)
	}

	redisCtr, err := rediscontainer.Run(ctx, "redis:7-alpine")
	if redisCtr != nil {
		defer func() { _ = redisCtr.Terminate(context.Background()) }()
	}
	if err != nil {
		return 0, fmt.Errorf("start redis: %w", err)
	}

	natsCtr, err := natscontainer.Run(ctx, "nats:alpine")
	if natsCtr != nil {
		defer func() { _ = natsCtr.Terminate(context.Background()) }()
	}
	if err != nil {
		return 0, fmt.Errorf("start nats: %w", err)
	}

	pgURL, err := pgCtr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return 0, err
	}
	testPool, err = pgxpool.New(ctx, pgURL)
	if err != nil {
		return 0, fmt.Errorf("connect postgres: %w", err)
	}
	defer testPool.Close()

	if err := applyMigrations(ctx, testPool); err != nil {
		return 0, err
	}

	redisURL, err := redisCtr.ConnectionString(ctx)
	if err != nil {
		return 0, err
	}
	parsedRedisURL, err := url.Parse(redisURL)
	if err != nil {
		return 0, err
	}
	testRedisAddr = parsedRedisURL.Host

	testNATSURL, err = natsCtr.ConnectionString(ctx)
	if err != nil {
		return 0, err
	}

	code := m.Run()
	if err := writeReport("report.html"); err != nil {
		return 0, fmt.Errorf("write report: %w", err)
	}
	absPath, _ := filepath.Abs("report.html")
	fmt.Println("integration report:", absPath)
	return code, nil
}

func applyMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	files, err := filepath.Glob("../migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(files)

	for _, file := range files {
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		up, _, _ := bytes.Cut(raw, []byte("-- +goose Down"))
		if _, err := pool.Exec(ctx, string(up)); err != nil {
			return fmt.Errorf("apply %s: %w", file, err)
		}
	}
	return nil
}

type testApp struct {
	baseURL string
	redis   *redis.Client
	broker  *broker.Client
	storage *fakeStorage
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	ctx := context.Background()

	_, err := testPool.Exec(ctx, "TRUNCATE rides, sessions, users RESTART IDENTITY CASCADE")
	require.NoError(t, err)

	redisClient := db.NewRedisClient(db.RedisConfig{Addr: testRedisAddr})
	require.NoError(t, redisClient.FlushDB(ctx).Err())

	brokerClient, err := broker.Init(broker.Config{
		URL:  testNATSURL,
		Name: "taxi-api-test",
	})
	require.NoError(t, err)
	_ = brokerClient.JS.DeleteStream(ctx, "RIDES")
	_ = brokerClient.JS.DeleteStream(ctx, "USERS")

	logger := zerolog.Nop()
	authManager, err := auth.NewManager(auth.Config{
		JWTSecret:      "test-secret",
		AccessTokenTTL: time.Hour,
		EncryptionKeys: map[int]string{
			1: base64.StdEncoding.EncodeToString(make([]byte, 32)),
		},
	})
	require.NoError(t, err)

	osrm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":"Ok","routes":[{"distance":1000,"duration":60}]}`))
	}))

	store := repository.NewCachedQuerier(db.NewStore(testPool), repository.NewRedisCache(redisClient))
	require.NoError(t, router.RegisterEvents(
		ctx,
		brokerClient,
		redisClient,
		store,
		&fakeMailer{},
		"http://localhost:8080",
		"http://localhost:8080",
		&logger,
	))

	hub, err := drivers.NewHub(brokerClient, &logger)
	require.NoError(t, err)

	fakeStore := newFakeStorage()

	e := echo.New()
	e.Use(middleware.Recover())
	api := network.NewApi(e, network.NewRequestValidator())
	api.Logger = &logger
	router.Register(api, router.Deps{
		Store:           store,
		Redis:           redisClient,
		Broker:          brokerClient,
		Storage:         fakeStore,
		Hub:             hub,
		Validate:        api.Validator,
		Auth:            authManager,
		OSRM:            geo.NewOSRMClient(osrm.URL, osrm.Client()),
		BackendBaseURL:  "http://localhost:8080",
		FrontendBaseURL: "http://localhost:8080",
		IsDev:           true,
		Logger:          &logger,
	})

	server := httptest.NewServer(e)
	t.Cleanup(func() {
		server.Close()
		hub.Close()
		brokerClient.Close()
		_ = redisClient.Close()
		osrm.Close()
	})

	return &testApp{
		baseURL: server.URL,
		redis:   redisClient,
		broker:  brokerClient,
		storage: fakeStore,
	}
}

type apiResponse[T any] struct {
	StatusCode int    `json:"-"`
	Success    bool   `json:"success"`
	Status     int    `json:"status"`
	Message    string `json:"message"`
	Code       string `json:"code"`
	Data       T      `json:"data"`
}

func doJSONRequest[T any](method, url, token string, body any) (apiResponse[T], error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return apiResponse[T]{}, err
		}
		reader = bytes.NewReader(data)
	}

	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		return apiResponse[T]{}, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return apiResponse[T]{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return apiResponse[T]{}, err
	}

	var envelope apiResponse[T]
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return apiResponse[T]{}, fmt.Errorf("decode response %q: %w", string(raw), err)
	}
	envelope.StatusCode = resp.StatusCode
	return envelope, nil
}

func doJSON[T any](t *testing.T, method, url, token string, body any) apiResponse[T] {
	t.Helper()
	envelope, err := doJSONRequest[T](method, url, token, body)
	require.NoError(t, err)
	return envelope
}

type authData struct {
	AccessToken string `json:"access_token"`
	User        struct {
		ID int64 `json:"id"`
	} `json:"user"`
}

func (a *testApp) register(t *testing.T, userType string) (int64, string) {
	t.Helper()
	n := userSeq.Add(1)
	res := doJSON[authData](t, http.MethodPost, a.baseURL+"/api/v1/users/register", "", map[string]any{
		"email":     fmt.Sprintf("user%d@example.com", n),
		"name":      fmt.Sprintf("User %d", n),
		"username":  fmt.Sprintf("user%d", n),
		"password":  "password123",
		"user_type": userType,
	})
	require.Equal(t, http.StatusCreated, res.StatusCode, res.Message)
	require.True(t, res.Success)
	return res.Data.User.ID, res.Data.AccessToken
}

type locationBody struct {
	Location geo.Location `json:"location"`
}

func (a *testApp) updateLocation(t *testing.T, token string, loc geo.Location) apiResponse[struct{}] {
	t.Helper()
	return doJSON[struct{}](t, http.MethodPost, a.baseURL+"/api/v1/drivers/me/location", token, locationBody{Location: loc})
}

type wsTicketData struct {
	Ticket string `json:"ticket"`
}

func (a *testApp) createWSTicket(t *testing.T, token string) string {
	t.Helper()
	res := doJSON[wsTicketData](t, http.MethodPost, a.baseURL+"/api/v1/drivers/ws-ticket", token, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	return res.Data.Ticket
}

type requestRideData struct {
	QuoteID string `json:"qoute_id"`
}

func (a *testApp) requestRide(t *testing.T, token string, origin, destination geo.Location) requestRideData {
	t.Helper()
	res := doJSON[requestRideData](t, http.MethodPost, a.baseURL+"/api/v1/rides/request", token, map[string]any{
		"origin":      origin,
		"destination": destination,
	})
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	return res.Data
}

type confirmRideData struct {
	RideID int64 `json:"ride_id"`
}

func (a *testApp) confirmRide(t *testing.T, token, quoteID string) int64 {
	t.Helper()
	res := doJSON[confirmRideData](t, http.MethodPost, a.baseURL+"/api/v1/api/rides/"+quoteID, token, nil)
	require.Equal(t, http.StatusOK, res.StatusCode, res.Message)
	return res.Data.RideID
}

type rideStatusData struct {
	RideID int64  `json:"ride_id"`
	Status string `json:"status"`
}

func (a *testApp) acceptRide(t *testing.T, token string, rideID int64) apiResponse[rideStatusData] {
	t.Helper()
	return doJSON[rideStatusData](t, http.MethodPatch, fmt.Sprintf("%s/api/v1/rides/%d/accept", a.baseURL, rideID), token, nil)
}

func (a *testApp) completeRide(t *testing.T, token string, rideID int64) apiResponse[rideStatusData] {
	t.Helper()
	return doJSON[rideStatusData](t, http.MethodPatch, fmt.Sprintf("%s/api/v1/rides/%d/complete", a.baseURL, rideID), token, nil)
}

func (a *testApp) cancelRide(t *testing.T, token string, rideID int64, reason string) apiResponse[rideStatusData] {
	t.Helper()
	return doJSON[rideStatusData](t, http.MethodPatch, fmt.Sprintf("%s/api/v1/rides/%d/cancel", a.baseURL, rideID), token, map[string]any{
		"reason": reason,
	})
}

func (a *testApp) rideStatus(t *testing.T, rideID int64) (status string, driverID *int64, cancelledBy *int64, reason *string) {
	t.Helper()
	err := testPool.QueryRow(context.Background(),
		"SELECT status::text, driver_id, cancelled_by, cancellation_reason FROM rides WHERE id = $1",
		rideID,
	).Scan(&status, &driverID, &cancelledBy, &reason)
	require.NoError(t, err)
	return status, driverID, cancelledBy, reason
}

func (a *testApp) rawCandidateIDs(rideID int64) ([]int64, error) {
	members, err := a.redis.SMembers(context.Background(), fmt.Sprintf("ride:candidates:%d", rideID)).Result()
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(members))
	for _, member := range members {
		id, err := strconv.ParseInt(member, 10, 64)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, nil
}

func (a *testApp) candidateIDs(t *testing.T, rideID int64) []int64 {
	t.Helper()
	ids, err := a.rawCandidateIDs(rideID)
	require.NoError(t, err)
	return ids
}

func wsURL(baseURL, ticket string) string {
	u := "ws" + strings.TrimPrefix(baseURL, "http") + "/api/v1/drivers/ws?ticket=" + url.QueryEscape(ticket)
	return u
}
