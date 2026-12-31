package broker

import (
	"context"
	"fmt"
	"sync"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

type Config struct {
	URL  string
	Name string

	User     string
	Password string
	Token    string

	MaxReconnects int
	ReconnectWait time.Duration
	Timeout       time.Duration

	JetStream []jetstream.JetStreamOpt
}

type Client struct {
	Conn *natsgo.Conn
	JS   jetstream.JetStream

	mu        sync.Mutex
	consumers []jetstream.ConsumeContext
}

func Init(cfg Config) (*Client, error) {
	if cfg.URL == "" {
		cfg.URL = natsgo.DefaultURL
	}

	opts := make([]natsgo.Option, 0, 6)
	if cfg.Name != "" {
		opts = append(opts, natsgo.Name(cfg.Name))
	}
	if cfg.User != "" {
		opts = append(opts, natsgo.UserInfo(cfg.User, cfg.Password))
	} else if cfg.Token != "" {
		opts = append(opts, natsgo.Token(cfg.Token))
	}
	if cfg.MaxReconnects != 0 {
		opts = append(opts, natsgo.MaxReconnects(cfg.MaxReconnects))
	}
	if cfg.ReconnectWait > 0 {
		opts = append(opts, natsgo.ReconnectWait(cfg.ReconnectWait))
	}
	if cfg.Timeout > 0 {
		opts = append(opts, natsgo.Timeout(cfg.Timeout))
	}

	conn, err := natsgo.Connect(cfg.URL, opts...)
	if err != nil {
		return nil, fmt.Errorf("connect to nats: %w", err)
	}

	js, err := jetstream.New(conn, cfg.JetStream...)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("create jetstream: %w", err)
	}

	return &Client{Conn: conn, JS: js}, nil
}

func (c *Client) Publish(subject string, payload []byte) error {
	if err := c.Conn.Publish(subject, payload); err != nil {
		return fmt.Errorf("publish %s: %w", subject, err)
	}
	return nil
}

func (c *Client) Subscribe(subject string, handler natsgo.MsgHandler) (*natsgo.Subscription, error) {
	sub, err := c.Conn.Subscribe(subject, handler)
	if err != nil {
		return nil, fmt.Errorf("subscribe %s: %w", subject, err)
	}
	return sub, nil
}

func (c *Client) PublishJS(
	ctx context.Context,
	subject string,
	payload []byte,
	opts ...jetstream.PublishOpt,
) (*jetstream.PubAck, error) {
	ack, err := c.JS.Publish(ctx, subject, payload, opts...)
	if err != nil {
		return nil, fmt.Errorf("publish %s: %w", subject, err)
	}
	return ack, nil
}

// creates the stream or updates it to match cfg
func (c *Client) EnsureStream(ctx context.Context, cfg jetstream.StreamConfig) error {
	if _, err := c.JS.CreateOrUpdateStream(ctx, cfg); err != nil {
		return fmt.Errorf("ensure %s stream: %w", cfg.Name, err)
	}
	return nil
}

// creates/updates a durable consumer on stream and starts
// handling its messages. It is stopped automatically by Close
func (c *Client) Consume(
	ctx context.Context,
	stream string,
	cfg jetstream.ConsumerConfig,
	handler jetstream.MessageHandler,
) error {
	consumer, err := c.JS.CreateOrUpdateConsumer(ctx, stream, cfg)
	if err != nil {
		return fmt.Errorf("create %s consumer: %w", cfg.Durable, err)
	}

	cc, err := consumer.Consume(handler)
	if err != nil {
		return fmt.Errorf("start %s consumer: %w", cfg.Durable, err)
	}

	c.mu.Lock()
	c.consumers = append(c.consumers, cc)
	c.mu.Unlock()
	return nil
}

// stops every consumer started with Consume, then drains the connection
func (c *Client) Close() {
	if c == nil || c.Conn == nil {
		return
	}

	c.mu.Lock()
	for _, cc := range c.consumers {
		cc.Stop()
	}
	c.consumers = nil
	c.mu.Unlock()

	_ = c.Conn.Drain()
}
