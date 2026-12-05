package nats

import (
	"fmt"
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

func (c *Client) Close() {
	if c == nil || c.Conn == nil {
		return
	}
	_ = c.Conn.Drain()
}
