package usecase

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"time"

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

// MaxAuditExport bounds an export.
const MaxAuditExport = 10000

// List returns the records, newest first.
func (s *Audit) List(ctx context.Context, org, user int64, f model.AuditFilter, limit, offset int32) ([]model.AuditEvent, int64, error) {
	return s.read(ctx, org, user, "read", f, limit, offset)
}

// Export returns the newest MaxAuditExport records and how many match.
func (s *Audit) Export(ctx context.Context, org, user int64, f model.AuditFilter) ([]model.AuditEvent, int64, error) {
	return s.read(ctx, org, user, "exported", f, MaxAuditExport, 0)
}

// read returns records and notes in the log who read them, with which filters.
func (s *Audit) read(ctx context.Context, org, user int64, action string, f model.AuditFilter, limit, offset int32) ([]model.AuditEvent, int64, error) {
	arg := db.ListWorkAuditEventsParams{
		OrganizationID: org, Actors: f.Actors, Resources: f.Resources, Actions: f.Actions, HideReads: f.HideReads, LimitCount: limit, OffsetCount: offset,
	}
	payload := map[string]any{"limit": limit, "offset": offset}
	if f.MaxSeq != nil {
		arg.MaxSeq = pgtype.Int8{Int64: *f.MaxSeq, Valid: true}
		payload["max_seq"] = *f.MaxSeq
	}
	if len(f.Actors) > 0 {
		payload["actor_uuids"] = f.Actors
	}
	if len(f.Resources) > 0 {
		payload["resources"] = f.Resources
	}
	if len(f.Actions) > 0 {
		payload["actions"] = f.Actions
	}
	if f.From != nil {
		arg.FromAt = pgtype.Timestamptz{Time: *f.From, Valid: true}
		payload["from"] = f.From.UTC().Format(time.RFC3339)
	}
	if f.To != nil {
		arg.ToAt = pgtype.Timestamptz{Time: *f.To, Valid: true}
		payload["to"] = f.To.UTC().Format(time.RFC3339)
	}
	if f.HideReads {
		payload["hide_reads"] = true
	}
	var out []model.AuditEvent
	var total int64
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		rows, err := q.ListWorkAuditEvents(ctx, arg)
		if err != nil {
			return err
		}
		if total, err = q.CountWorkAuditEvents(ctx, db.CountWorkAuditEventsParams{
			OrganizationID: org, MaxSeq: arg.MaxSeq, Actors: arg.Actors, Resources: arg.Resources, Actions: arg.Actions,
			FromAt: arg.FromAt, ToAt: arg.ToAt, HideReads: arg.HideReads,
		}); err != nil {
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
		return audit.Append(ctx, q, org, auditRead(user, action, payload))
	})
	if err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// Facets lists the resources and actions in the log. It tells about no record,
// so it is not recorded.
func (s *Audit) Facets(ctx context.Context, org int64) ([]model.AuditFacet, error) {
	rows, err := s.q.ListWorkAuditFacets(ctx, org)
	if err != nil {
		return nil, err
	}
	out := []model.AuditFacet{}
	for _, r := range rows {
		if len(out) == 0 || out[len(out)-1].Resource != r.Resource {
			out = append(out, model.AuditFacet{Resource: r.Resource})
		}
		last := &out[len(out)-1]
		last.Actions = append(last.Actions, r.Action)
	}
	return out, nil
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
