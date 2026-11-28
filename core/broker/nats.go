package broker

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/c1r5/tg-monitor/core/contracts"
	"github.com/c1r5/tg-monitor/core/model"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	subject    = "tg.messages"
	streamName = "TG_MESSAGES"
)

var _ contracts.Publisher = (*Client)(nil)

// Client publishes to the TG_MESSAGES JetStream.
type Client struct {
	conn *nats.Conn
	js   jetstream.JetStream
}

// Open connects to url and ensures the stream exists.
func Open(ctx context.Context, url string) (*Client, error) {
	conn, err := nats.Connect(url)
	if err != nil {
		return nil, fmt.Errorf("nats: %w", err)
	}
	js, err := jetstream.New(conn)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("nats: %w", err)
	}
	_, err = js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:     streamName,
		Subjects: []string{subject},
	})
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("nats stream: %w", err)
	}
	return &Client{conn: conn, js: js}, nil
}

// Close drains the connection.
func (c *Client) Close() {
	_ = c.conn.Drain()
}

// Publish writes one JSON message to tg.messages.
func (c *Client) Publish(ctx context.Context, msg model.Published) error {
	raw, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	if _, err := c.js.Publish(ctx, subject, raw); err != nil {
		return fmt.Errorf("publicar: %w", err)
	}
	return nil
}
