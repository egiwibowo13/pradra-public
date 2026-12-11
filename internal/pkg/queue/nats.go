package queue

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// NATS is a JetStream-backed Queue. A JetStream stream durable-subscribes to
// the training subject; the worker acks processed messages and redelivers
// failures (driving the retry path in the training service).
type NATS struct {
	nc  *nats.Conn
	js  jetstream.JetStream
	cfg NATSConfig
}

// NATSConfig configures the NATS queue.
type NATSConfig struct {
	URL      string
	Stream   string // JetStream stream name, e.g. "AIFORGE"
	Subject  string // base subject, e.g. "aiforge.training"
	MaxWait  time.Duration
	Replicas int
}

// NewNATS connects to the NATS server and ensures the stream exists.
func NewNATS(ctx context.Context, cfg NATSConfig) (*NATS, error) {
	if cfg.URL == "" {
		return nil, fmt.Errorf("queue: NATS URL is required")
	}
	if cfg.Stream == "" {
		cfg.Stream = "AIFORGE"
	}
	if cfg.Subject == "" {
		cfg.Subject = "aiforge.training"
	}
	if cfg.MaxWait == 0 {
		cfg.MaxWait = 30 * time.Second
	}
	nc, err := nats.Connect(cfg.URL, nats.Name("aiforge-control-plane"))
	if err != nil {
		return nil, fmt.Errorf("queue: nats connect: %w", err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("queue: jetstream new: %w", err)
	}
	// Ensure the stream exists (idempotent). Use WorkQueue retention so each
	// message is delivered to a single consumer.
	_, err = js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:      cfg.Stream,
		Subjects:  []string{cfg.Subject + ".>"},
		Retention: jetstream.WorkQueuePolicy,
		Replicas:  1,
	})
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("queue: create stream: %w", err)
	}
	return &NATS{nc: nc, js: js, cfg: cfg}, nil
}

// Publish enqueues a message to {subject}.{m.ID}.
func (n *NATS) Publish(ctx context.Context, subject string, m Message) error {
	full := n.cfg.Subject + "." + subject
	if _, err := n.js.Publish(ctx, full, m.Body,
		jetstream.WithMsgID(m.ID)); err != nil {
		return fmt.Errorf("queue: publish: %w", err)
	}
	return nil
}

// Subscribe creates a durable consumer and dispatches messages to h. The
// returned function cancels the consumer. Run in the worker goroutine; this
// blocks until the unsubscribe function is called.
func (n *NATS) Subscribe(subject string, h Handler) (func() error, error) {
	filter := n.cfg.Subject + "." + subject
	consumer, err := n.js.CreateOrUpdateConsumer(context.Background(),
		n.cfg.Stream, jetstream.ConsumerConfig{
			Durable:       "aiforge-worker",
			FilterSubject: filter,
			AckPolicy:     jetstream.AckExplicitPolicy,
			AckWait:       5 * time.Minute,
			MaxDeliver:    5,
		})
	if err != nil {
		return nil, fmt.Errorf("queue: create consumer: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	// Fetch messages continuously.
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			default:
			}
			msgs, err := consumer.FetchNoWait(16)
			if err != nil {
				if err == jetstream.ErrNoMessages {
					select {
					case <-ctx.Done():
						return
					case <-time.After(500 * time.Millisecond):
					}
					continue
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
				continue
			}
			for msg := range msgs.Messages() {
				meta, err := msg.Metadata()
				var seq string
				if err == nil && meta != nil {
					seq = strconv.FormatUint(meta.Sequence.Stream, 10)
				}
				m := Message{ID: seq, Body: msg.Data()}
				if err := h(ctx, m); err != nil {
					_ = msg.Nak()
					continue
				}
				_ = msg.Ack()
			}
		}
	}()
	return func() error {
		cancel()
		return nil
	}, nil
}

// Close releases the NATS connection.
func (n *NATS) Close() error {
	n.nc.Close()
	return nil
}
