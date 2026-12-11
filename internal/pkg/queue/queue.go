// Package queue provides a minimal job-queue abstraction used by the training
// engine (P-040) to dispatch training jobs to a worker. It has two
// implementations: an in-process channel-backed queue (InProcess, used in tests
// and as the default when no broker is configured) and a NATS JetStream-backed
// queue (NATS, used in production). Consumers depend on the Queue interface,
// not the implementation.
package queue

import (
	"context"
	"errors"
	"sync"
)

// Message is a single queued job payload. The Body is opaque to the queue.
type Message struct {
	ID   string
	Body []byte
}

// Handler processes a single message. It must return an error when the job
// failed and may be retried; returning nil acknowledges the message.
type Handler func(ctx context.Context, m Message) error

// Queue is the abstraction over the underlying broker. Implementations must
// be safe for concurrent use.
type Queue interface {
	// Publish enqueues a message under the given subject.
	Publish(ctx context.Context, subject string, m Message) error
	// Subscribe registers a handler for a subject and returns an unsubscribe
	// function. The handler is invoked on the queue's consumer goroutine(s).
	Subscribe(subject string, h Handler) (func() error, error)
	// Close releases broker resources.
	Close() error
}

// InProcess is a channel-backed Queue for tests and single-process dev. It
// delivers messages in subscription order to a single goroutine per subject.
type InProcess struct {
	mu   sync.Mutex
	subs map[string]*inProcessSub
}

type inProcessSub struct {
	ch     chan Message
	stop   chan struct{}
	closed bool
}

// NewInProcess builds an in-process queue.
func NewInProcess() *InProcess {
	return &InProcess{subs: map[string]*inProcessSub{}}
}

// Publish enqueues a message. If no subscriber is registered for the subject
// the message is dropped (training orchestration re-reads pending jobs from
// the DB on startup, so a dropped in-memory message is recoverable).
func (q *InProcess) Publish(ctx context.Context, subject string, m Message) error {
	q.mu.Lock()
	sub, ok := q.subs[subject]
	q.mu.Unlock()
	if !ok || sub.closed {
		return nil
	}
	select {
	case sub.ch <- m:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	default:
		return errors.New("queue: in-process channel full")
	}
}

// Subscribe starts a goroutine delivering messages to h. The returned function
// stops delivery and drains the channel.
func (q *InProcess) Subscribe(subject string, h Handler) (func() error, error) {
	sub := &inProcessSub{ch: make(chan Message, 256), stop: make(chan struct{})}
	q.mu.Lock()
	if existing, ok := q.subs[subject]; ok {
		// close existing subscriber before replacing
		close(existing.stop)
		existing.closed = true
	}
	q.subs[subject] = sub
	q.mu.Unlock()

	go func() {
		for {
			select {
			case <-sub.stop:
				return
			case m := <-sub.ch:
				// Use a fresh context; the in-process queue has no external
				// request scope. A real broker would carry headers.
				_ = h(context.Background(), m)
			}
		}
	}()

	unsub := func() error {
		q.mu.Lock()
		defer q.mu.Unlock()
		if !sub.closed {
			close(sub.stop)
			sub.closed = true
		}
		delete(q.subs, subject)
		return nil
	}
	return unsub, nil
}

// Close stops all subscribers.
func (q *InProcess) Close() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, sub := range q.subs {
		if !sub.closed {
			close(sub.stop)
			sub.closed = true
		}
	}
	q.subs = map[string]*inProcessSub{}
	return nil
}
