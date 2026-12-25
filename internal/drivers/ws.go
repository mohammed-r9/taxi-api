package drivers

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v5"
	"github.com/mohammed-r9/taxi-api/internal/apperrors"
	"github.com/mohammed-r9/taxi-api/internal/auth"
	"github.com/mohammed-r9/taxi-api/internal/geo"
	"github.com/mohammed-r9/taxi-api/internal/network"
	"github.com/mohammed-r9/taxi-api/nats"
	natsgo "github.com/nats-io/nats.go"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

const (
	RideCandidatesSubject = "ride.candidates"
	wsWriteTimeout        = 5 * time.Second
	wsTicketPrefix        = "ws:ticket:"
	wsTicketTTL           = 30 * time.Second
	wsMaxConcurrentWrites = 64
)

func wsTicketKey(token auth.OpaqueToken) string {
	hash := token.Hash()
	return wsTicketPrefix + hex.EncodeToString(hash[:])
}

type RideOffer struct {
	RideID      int64        `json:"ride_id"`
	UserID      int64        `json:"user_id"`
	Origin      geo.Location `json:"origin"`
	Destination geo.Location `json:"destination"`
	Fare        float64      `json:"fare"`
	ETA         time.Time    `json:"eta"`
	ExpiresAt   time.Time    `json:"expires_at"`
}

type RideCandidatesEvent struct {
	RideOffer
	DriverIDs []int64 `json:"driver_ids"`
}

type clientConn struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

type Hub struct {
	sub    *natsgo.Subscription
	logger *zerolog.Logger
	sem    chan struct{}

	mu      sync.RWMutex
	clients map[int64]*clientConn
}

func NewHub(client *nats.Client, logger *zerolog.Logger) (*Hub, error) {
	hub := &Hub{
		logger:  logger,
		sem:     make(chan struct{}, wsMaxConcurrentWrites),
		clients: make(map[int64]*clientConn),
	}

	sub, err := client.Conn.Subscribe(RideCandidatesSubject, func(msg *natsgo.Msg) {
		hub.handleCandidates(msg.Data)
	})
	if err != nil {
		return nil, apperrors.Here(err)
	}
	hub.sub = sub
	return hub, nil
}

func (h *Hub) Close() {
	if h.sub != nil {
		_ = h.sub.Unsubscribe()
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.clients {
		_ = c.conn.Close()
	}
	h.clients = make(map[int64]*clientConn)
}

func (h *Hub) add(driverID int64, conn *websocket.Conn) *clientConn {
	c := &clientConn{conn: conn}

	h.mu.Lock()
	old := h.clients[driverID]
	h.clients[driverID] = c
	h.mu.Unlock()

	if old != nil {
		old.mu.Lock()
		_ = old.conn.WriteControl(
			websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseNormalClosure, "replaced"),
			time.Now().Add(wsWriteTimeout),
		)
		_ = old.conn.Close()
		old.mu.Unlock()
	}
	return c
}

func (h *Hub) remove(driverID int64, c *clientConn) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.clients[driverID] == c {
		delete(h.clients, driverID)
	}
}

func (h *Hub) handleCandidates(data []byte) {
	var event RideCandidatesEvent
	if err := json.Unmarshal(data, &event); err != nil {
		h.logger.Error().Err(err).Msg("discarding invalid ride candidates event")
		return
	}

	h.logger.Info().
		Int64("ride_id", event.RideID).
		Int("drivers", len(event.DriverIDs)).
		Msg("ride candidates event received")

	payload, err := json.Marshal(event.RideOffer)
	if err != nil {
		h.logger.Error().Err(err).Msg("failed to marshal ride offer")
		return
	}

	for _, driverID := range event.DriverIDs {
		h.send(driverID, payload)
	}
}

func (h *Hub) send(driverID int64, payload []byte) {
	h.mu.RLock()
	c, ok := h.clients[driverID]
	h.mu.RUnlock()
	if !ok {
		return
	}

	h.sem <- struct{}{}
	go func() {
		defer func() { <-h.sem }()
		h.write(driverID, c, payload)
	}()
}

func (h *Hub) write(driverID int64, c *clientConn, payload []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()

	_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	if err := c.conn.WriteMessage(websocket.TextMessage, payload); err != nil {
		h.remove(driverID, c)
		_ = c.conn.Close()
	}
}

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func (h *Handler) CreateWSTicket(ctx context.Context, _ *struct{}, user *auth.UserAccessData) (*network.BaseResponse[WSTicketResponse], error) {
	token := auth.NewOpaqueToken()
	if err := h.Redis.Set(ctx, wsTicketKey(token), strconv.FormatInt(user.UserID, 10), wsTicketTTL).Err(); err != nil {
		return nil, apperrors.Here(err)
	}

	return network.NewSuccessResponse(http.StatusOK, WSTicketResponse{
		Ticket: token.String(),
	}, "websocket ticket created"), nil
}

func (h *Handler) ConnectWS(c *echo.Context) error {
	ticket, err := auth.ParseOpaqueToken(c.QueryParam("ticket"))
	if err != nil {
		return apperrors.Here(apperrors.InvalidToken)
	}

	userIDRaw, err := h.Redis.GetDel(c.Request().Context(), wsTicketKey(ticket)).Result()
	if errors.Is(err, redis.Nil) {
		return apperrors.Here(apperrors.InvalidToken)
	}
	if err != nil {
		return apperrors.Here(err)
	}

	userID, err := strconv.ParseInt(userIDRaw, 10, 64)
	if err != nil {
		return apperrors.Here(apperrors.InvalidToken)
	}

	conn, err := wsUpgrader.Upgrade(c.Response(), c.Request(), nil)
	if err != nil {
		return err
	}

	client := h.Hub.add(userID, conn)
	h.Hub.logger.Info().Int64("driver_id", userID).Msg("driver websocket connected")
	defer func() {
		h.Hub.remove(userID, client)
		_ = conn.Close()
	}()

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return nil
		}
	}
}
