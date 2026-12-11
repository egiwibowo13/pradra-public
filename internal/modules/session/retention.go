package session

import (
	"context"
	"time"
)

// Retention is not optional and was not deferred. Chat history is the
// fastest-growing table on the platform and the one most reliably full of PII, so
// the windows exist from the first day rather than being retrofitted once a
// disclosure request arrives.
//
// Three windows, narrowest first, because the parts of a transcript age at very
// different rates:
//
//  1. Digest — the bulkiest and most PII-dense part, and useless once the
//     conversation has moved on. Cleared first, leaving the readable transcript.
//  2. Idle session — soft-deleted, so it is recoverable while an operator still
//     might need it.
//  3. Purge — the soft-deleted rows finally go. agent_runs keeps its trace
//     (ON DELETE SET NULL): deleting a conversation must not delete the audit
//     record of what an agent actually did.
type RetentionConfig struct {
	// DigestTTL is how long a tool digest is replayable.
	DigestTTL time.Duration
	// IdleTTL is how long a session with no new turns survives before being
	// soft-deleted.
	IdleTTL time.Duration
	// PurgeAfter is how long a soft-deleted session survives before it is
	// hard-deleted.
	PurgeAfter time.Duration
	// Interval is how often the sweep runs.
	Interval time.Duration
	// BatchSize bounds the rows one statement touches. The sweep loops until a
	// pass comes back short, so a large backlog still drains — in bounded steps
	// that never hold a long lock on the table the serving path reads.
	BatchSize int
	// MaxBatches bounds one sweep's work so a huge backlog cannot monopolize the
	// process; the remainder is picked up on the next tick.
	MaxBatches int
}

// DefaultRetentionConfig returns the shipped windows.
func DefaultRetentionConfig() RetentionConfig {
	return RetentionConfig{
		DigestTTL:  7 * 24 * time.Hour,
		IdleTTL:    90 * 24 * time.Hour,
		PurgeAfter: 30 * 24 * time.Hour,
		Interval:   time.Hour,
		BatchSize:  500,
		MaxBatches: 20,
	}
}

// normalize fills unset fields from the defaults. A zero or negative TTL
// disables that one window without disabling the others.
func (c RetentionConfig) normalize() RetentionConfig {
	d := DefaultRetentionConfig()
	if c.Interval <= 0 {
		c.Interval = d.Interval
	}
	if c.BatchSize <= 0 {
		c.BatchSize = d.BatchSize
	}
	if c.MaxBatches <= 0 {
		c.MaxBatches = d.MaxBatches
	}
	return c
}

// StartRetention runs the sweep on a ticker until the returned stop function is
// called. A zero interval or a nil repo disables it.
func (s *Service) StartRetention() func() {
	c := s.retention.normalize()
	if s.repo == nil || c.Interval <= 0 {
		return func() {}
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(c.Interval)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				s.SweepRetention(context.Background())
			}
		}
	}()
	return func() {
		close(stop)
		<-done
	}
}

// SweepRetention runs one pass of all three windows. Exported so it can be
// driven directly by a test or an operator command rather than only by the
// ticker.
func (s *Service) SweepRetention(ctx context.Context) {
	c := s.retention.normalize()
	now := s.now()

	if c.DigestTTL > 0 {
		n := s.batched(ctx, c, func(cctx context.Context, limit int) (int64, error) {
			return s.repo.ClearDigestsOlderThan(cctx, now.Add(-c.DigestTTL), limit)
		})
		if n > 0 {
			s.log.Info("session retention: tool digests cleared", "count", n, "ttl", c.DigestTTL)
		}
	}
	if c.IdleTTL > 0 {
		n := s.batched(ctx, c, func(cctx context.Context, limit int) (int64, error) {
			return s.repo.SoftDeleteIdleBefore(cctx, now.Add(-c.IdleTTL), limit)
		})
		if n > 0 {
			s.log.Info("session retention: idle sessions soft-deleted", "count", n, "ttl", c.IdleTTL)
		}
	}
	if c.PurgeAfter > 0 {
		n := s.batched(ctx, c, func(cctx context.Context, limit int) (int64, error) {
			return s.repo.PurgeDeletedBefore(cctx, now.Add(-c.PurgeAfter), limit)
		})
		if n > 0 {
			s.log.Info("session retention: deleted sessions purged", "count", n, "after", c.PurgeAfter)
		}
	}
}

// batched repeats one bounded statement until a pass comes back short of the
// batch size (backlog drained) or MaxBatches is spent (deferred to the next
// tick). An error stops that window only — the other two still run, because a
// failure to clear digests is no reason to also stop purging deleted rows.
func (s *Service) batched(ctx context.Context, c RetentionConfig, step func(context.Context, int) (int64, error)) int64 {
	var total int64
	for i := 0; i < c.MaxBatches; i++ {
		n, err := step(ctx, c.BatchSize)
		if err != nil {
			s.log.Warn("session retention sweep failed", "err", err, "done_so_far", total)
			return total
		}
		total += n
		if int(n) < c.BatchSize {
			return total
		}
	}
	s.log.Info("session retention sweep hit its batch cap; remainder deferred to the next tick",
		"swept", total)
	return total
}
