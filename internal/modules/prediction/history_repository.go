package prediction

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/aiforge/aiforge/internal/pkg/db"
)

type historyRepo struct {
	pool *db.Pool
}

// NewHistoryRepository builds a pgx-backed HistoryRepository on the shared pool.
func NewHistoryRepository(pool *db.Pool) HistoryRepository {
	return &historyRepo{pool: pool}
}

const historyCols = "id, deployment_id, capability_id, user_id, inputs, outputs, status, error, latency_ms, input_tokens, output_tokens, cost_usd, retrieved_chunks, created_at"

func scanHistory(row pgx.Row) (*HistoryEvent, error) {
	e := &HistoryEvent{}
	var inputs, outputs, chunks []byte
	if err := row.Scan(
		&e.ID, &e.DeploymentID, &e.CapabilityID, &e.UserID,
		&inputs, &outputs, &e.Status, &e.Error, &e.LatencyMs,
		&e.InputTokens, &e.OutputTokens, &e.CostUSD, &chunks, &e.CreatedAt,
	); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(inputs, &e.Inputs); err != nil {
		return nil, fmt.Errorf("prediction history: decode inputs: %w", err)
	}
	if err := json.Unmarshal(outputs, &e.Outputs); err != nil {
		return nil, fmt.Errorf("prediction history: decode outputs: %w", err)
	}
	if len(chunks) > 0 && string(chunks) != "null" {
		if err := json.Unmarshal(chunks, &e.RetrievedChunks); err != nil {
			return nil, fmt.Errorf("prediction history: decode retrieved_chunks: %w", err)
		}
	}
	return e, nil
}

func (r *historyRepo) Insert(ctx context.Context, e *HistoryEvent) error {
	inputs, err := json.Marshal(orEmpty(e.Inputs))
	if err != nil {
		return fmt.Errorf("prediction history: marshal inputs: %w", err)
	}
	outputs, err := json.Marshal(orEmpty(e.Outputs))
	if err != nil {
		return fmt.Errorf("prediction history: marshal outputs: %w", err)
	}
	status := e.Status
	if status == "" {
		status = HistorySucceeded
	}
	chunks, err := json.Marshal(orEmptyChunks(e.RetrievedChunks))
	if err != nil {
		return fmt.Errorf("prediction history: marshal retrieved_chunks: %w", err)
	}
	_, err = r.pool.Exec(ctx, `
INSERT INTO prediction_history (deployment_id, capability_id, user_id, inputs, outputs, status, error, latency_ms, input_tokens, output_tokens, cost_usd, retrieved_chunks)
VALUES ($1, $2, $3, $4::jsonb, $5::jsonb, $6, $7, $8, $9, $10, $11, $12::jsonb)`,
		e.DeploymentID, e.CapabilityID, e.UserID, string(inputs), string(outputs), status, e.Error, e.LatencyMs,
		e.InputTokens, e.OutputTokens, e.CostUSD, string(chunks))
	if err != nil {
		return fmt.Errorf("prediction history: insert: %w", err)
	}
	return nil
}

func (r *historyRepo) ListByDeployment(ctx context.Context, q HistoryQuery) ([]*HistoryEvent, int, error) {
	q.Normalize()
	where := "deployment_id = $1"
	args := []any{q.DeploymentID}
	n := 2
	if q.From != nil {
		where += fmt.Sprintf(" AND created_at >= $%d", n)
		args = append(args, *q.From)
		n++
	}
	if q.To != nil {
		where += fmt.Sprintf(" AND created_at < $%d", n)
		args = append(args, *q.To)
		n++
	}
	listArgs := append(append([]any{}, args...), q.PageSize, q.Offset())
	query := fmt.Sprintf(`
SELECT %s
FROM prediction_history
WHERE %s
ORDER BY created_at DESC
LIMIT $%d OFFSET $%d`, historyCols, where, n, n+1)
	rows, err := r.pool.Query(ctx, query, listArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("prediction history: query: %w", err)
	}
	defer rows.Close()
	var out []*HistoryEvent
	for rows.Next() {
		e, err := scanHistory(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	countQ := fmt.Sprintf(`SELECT count(*) FROM prediction_history WHERE %s`, where)
	if err := r.pool.QueryRow(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("prediction history: count: %w", err)
	}
	return out, total, nil
}

// ListSucceededInWindow returns the succeeded predictions served by a
// deployment within [from, to), newest first, capped at limit. Drift detection
// (P-082) compares this sample against the training baseline.
//
// Failed predictions are excluded: a request rejected by contract validation
// never reached the model, so its inputs say nothing about the distribution the
// model is actually seeing — counting them would report drift every time a
// caller shipped a bad client.
func (r *historyRepo) ListSucceededInWindow(ctx context.Context, deploymentID uuid.UUID, from, to time.Time, limit int) ([]*HistoryEvent, error) {
	if limit <= 0 {
		limit = 1000
	}
	rows, err := r.pool.Query(ctx, `
SELECT `+historyCols+`
FROM prediction_history
WHERE deployment_id = $1 AND status = 'succeeded' AND created_at >= $2 AND created_at < $3
ORDER BY created_at DESC
LIMIT $4`, deploymentID, from, to, limit)
	if err != nil {
		return nil, fmt.Errorf("prediction history: query window: %w", err)
	}
	defer rows.Close()
	out := []*HistoryEvent{}
	for rows.Next() {
		e, err := scanHistory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *historyRepo) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM prediction_history WHERE created_at < $1`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("prediction history: delete old: %w", err)
	}
	return tag.RowsAffected(), nil
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

func orEmptyChunks(c []RetrievedChunk) []RetrievedChunk {
	if c == nil {
		return []RetrievedChunk{}
	}
	return c
}
