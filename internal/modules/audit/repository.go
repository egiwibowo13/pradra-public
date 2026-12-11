package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/aiforge/aiforge/internal/pkg/db"
	domerr "github.com/aiforge/aiforge/internal/pkg/errors"
)

// Repository is the persistence boundary for audit logs.
type Repository interface {
	Insert(ctx context.Context, e Event) error
	List(ctx context.Context, p ListParams) ([]*AuditLog, int, error)
}

type repo struct {
	pool *db.Pool
}

// NewRepository builds a pgx-backed Repository on the shared pool.
func NewRepository(pool *db.Pool) Repository {
	return &repo{pool: pool}
}

const auditCols = "id, organization_id, actor_id, actor_type, action, resource_type, resource_id, details, ip, request_id, created_at"

func scanAudit(row pgx.Row) (*AuditLog, error) {
	a := &AuditLog{}
	var details []byte
	var ip, requestID *string
	if err := row.Scan(
		&a.ID, &a.OrganizationID, &a.ActorID, &a.ActorType, &a.Action,
		&a.ResourceType, &a.ResourceID, &details, &ip, &requestID, &a.CreatedAt,
	); err != nil {
		return nil, err
	}
	a.IP = ip
	a.RequestID = requestID
	if len(details) > 0 && string(details) != "null" {
		if err := json.Unmarshal(details, &a.Details); err != nil {
			return nil, fmt.Errorf("audit: decode details: %w", err)
		}
	}
	if a.Details == nil {
		a.Details = map[string]any{}
	}
	return a, nil
}

func (r *repo) Insert(ctx context.Context, e Event) error {
	details, err := json.Marshal(e.Details)
	if err != nil {
		return fmt.Errorf("audit: marshal details: %w", err)
	}
	if len(details) == 0 {
		details = []byte("{}")
	}
	_, err = r.pool.Exec(ctx, `
INSERT INTO audit_logs (organization_id, actor_id, actor_type, action, resource_type, resource_id, details, ip, request_id)
VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8, $9)`,
		e.OrganizationID, e.ActorID, e.ActorType, e.Action, e.ResourceType,
		e.ResourceID, string(details), nullableString(e.IP), nullableString(e.RequestID))
	return err
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (r *repo) List(ctx context.Context, p ListParams) ([]*AuditLog, int, error) {
	p.Normalize()

	conds := []string{}
	args := []any{}
	n := 1
	add := func(cond string, val any) {
		conds = append(conds, fmt.Sprintf(cond, n))
		args = append(args, val)
		n++
	}
	if p.ActorID != nil {
		add("actor_id = $%d", *p.ActorID)
	}
	if p.Action != "" {
		add("action = $%d", p.Action)
	}
	if p.ResourceType != "" {
		add("resource_type = $%d", p.ResourceType)
	}
	if p.ResourceID != nil {
		add("resource_id = $%d", *p.ResourceID)
	}
	if p.From != nil {
		add("created_at >= $%d", *p.From)
	}
	if p.To != nil {
		add("created_at < $%d", *p.To)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + joinStrings(conds, " AND ")
	}

	args = append(args, p.PageSize, p.Offset())
	q := fmt.Sprintf(`
SELECT %s FROM audit_logs%s
ORDER BY created_at DESC
LIMIT $%d OFFSET $%d`, auditCols, where, n, n+1)
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, 0, mapAuditErr(err)
	}
	defer rows.Close()

	var out []*AuditLog
	for rows.Next() {
		a, err := scanAudit(rows)
		if err != nil {
			return nil, 0, mapAuditErr(err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, mapAuditErr(err)
	}

	var total int
	countQ := "SELECT count(*) FROM audit_logs" + where
	// count uses the same filter args (without the limit/offset args).
	countArgs := args[:len(args)-2]
	if err := r.pool.QueryRow(ctx, countQ, countArgs...).Scan(&total); err != nil {
		return nil, 0, mapAuditErr(err)
	}
	return out, total, nil
}

func mapAuditErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domerr.New(domerr.CodeNotFound, "audit log not found")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		// 23513 = check_violation (e.g. immutability trigger raises via EXCEPTION)
		return domerr.New(domerr.CodeConflict, "audit write rejected")
	}
	return err
}

func joinStrings(ss []string, sep string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += sep
		}
		out += s
	}
	return out
}
