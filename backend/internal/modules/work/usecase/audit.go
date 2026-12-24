package usecase

import (
	"context"
	"encoding/hex"
	"encoding/json"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Audit reads the append-only audit log (TMS-11). Reading is recorded in the
// log itself; when that fails, nothing is returned.
type Audit struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// NewAudit builds the use case.
func NewAudit(pool *pgxpool.Pool, q *db.Queries) *Audit { return &Audit{pool: pool, q: q} }

// List returns the records, newest first. maxSeq leaves out newer ones, so
// pages do not move while reading adds records; nil is no limit.
func (s *Audit) List(ctx context.Context, org, user int64, maxSeq *int64, limit, offset int32) ([]model.AuditEvent, int64, error) {
	upTo := pgtype.Int8{}
	payload := map[string]any{"limit": limit, "offset": offset}
	if maxSeq != nil {
		upTo = pgtype.Int8{Int64: *maxSeq, Valid: true}
		payload["max_seq"] = *maxSeq
	}
	var out []model.AuditEvent
	var total int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		rows, err := q.ListWorkAuditEvents(ctx, db.ListWorkAuditEventsParams{OrganizationID: org, MaxSeq: upTo, LimitCount: limit, OffsetCount: offset})
		if err != nil {
			return err
		}
		if total, err = q.CountWorkAuditEvents(ctx, db.CountWorkAuditEventsParams{OrganizationID: org, MaxSeq: upTo}); err != nil {
			return err
		}
		out = make([]model.AuditEvent, 0, len(rows))
		for _, r := range rows {
			e, err := auditEvent(r)
			if err != nil {
				return err
			}
			out = append(out, e)
		}
		return audit.Append(ctx, q, org, auditRead(user, "read", payload))
	})
	if err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// Verify checks the whole hash chain of the organization. A broken chain is
// reported even when the check cannot be recorded: without its head the chain
// takes no more records.
func (s *Audit) Verify(ctx context.Context, org, user int64) (model.AuditVerification, error) {
	var out model.AuditVerification
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		r, err := q.VerifyWorkAudit(ctx, org)
		if err != nil {
			return err
		}
		out = model.AuditVerification{Valid: r.BrokenSeq == 0, Checked: r.Checked, HeadSeq: r.HeadSeq}
		if !out.Valid {
			out.BrokenSeq = &r.BrokenSeq
		}
		return audit.Append(ctx, q, org, auditRead(user, "verified", map[string]any{"valid": out.Valid, "head_seq": out.HeadSeq}))
	})
	if err != nil && out.BrokenSeq == nil {
		return model.AuditVerification{}, err
	}
	return out, nil
}

func auditRead(user int64, action string, payload map[string]any) audit.Entry {
	return audit.Entry{Actor: audit.User(user), Action: "work.audit." + action, Resource: "work.audit", Payload: payload}
}

func auditEvent(r db.ListWorkAuditEventsRow) (model.AuditEvent, error) {
	id := r.UserUuid
	if !id.Valid {
		id = r.AccountUuid
	}
	e := model.AuditEvent{
		UUID: r.Uuid, Seq: r.Seq, Client: r.Client, RequestID: r.RequestID, Action: r.Action, Resource: r.Resource,
		Actor:            model.AuditActor{Type: r.ActorType, UUID: uuidPtr(id), Email: r.ActorEmail, Name: r.ActorName, Surname: r.ActorSurname},
		ImpersonatorUUID: uuidPtr(r.ImpersonatorUserUuid), ViaSupport: r.ViaSupport, ResourceUUID: uuidPtr(r.ResourceUuid),
		Hash: hex.EncodeToString(r.Hash), CreatedAt: r.CreatedAt.Time.UTC(),
	}
	return e, json.Unmarshal(r.Payload, &e.Payload)
}

func uuidPtr(id pgtype.UUID) *uuid.UUID {
	if !id.Valid {
		return nil
	}
	out := uuid.UUID(id.Bytes)
	return &out
}
