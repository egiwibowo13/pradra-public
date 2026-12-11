package queue

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestInProcessPublishSubscribe(t *testing.T) {
	q := NewInProcess()
	defer q.Close()
	var got atomic.Int32
	unsub, err := q.Subscribe("jobs", func(ctx context.Context, m Message) error {
		got.Add(1)
		return nil
	})
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer unsub()
	for i := 0; i < 3; i++ {
		if err := q.Publish(context.Background(), "jobs", Message{ID: "x"}); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got.Load() == 3 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got.Load() != 3 {
		t.Fatalf("delivered = %d, want 3", got.Load())
	}
}

func TestInProcessPublishNoSubscriber(t *testing.T) {
	q := NewInProcess()
	defer q.Close()
	// No subscriber: publish is a no-op, not an error.
	if err := q.Publish(context.Background(), "jobs", Message{ID: "x"}); err != nil {
		t.Fatalf("Publish without subscriber: %v", err)
	}
}

func TestInProcessHandlerErrorDoesNotBlock(t *testing.T) {
	q := NewInProcess()
	defer q.Close()
	var got atomic.Int32
	unsub, _ := q.Subscribe("jobs", func(ctx context.Context, m Message) error {
		got.Add(1)
		return errBoom
	})
	defer unsub()
	_ = q.Publish(context.Background(), "jobs", Message{ID: "x"})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if got.Load() == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got.Load() != 1 {
		t.Fatalf("handler not invoked")
	}
}

var errBoom = errors.New("boom")
