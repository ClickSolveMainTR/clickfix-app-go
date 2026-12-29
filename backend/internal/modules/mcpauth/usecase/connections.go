package usecase

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/mcpauth/model"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// Viewer is who reads or changes the connected apps of an organization
// (TMS-71): a member sees and revokes their own connections; All (an admin of
// the organization) every member's.
type Viewer struct {
	Actor
	Org int64
	All bool
}

// member is the user filter of the queries: nil for an admin.
func (v Viewer) member() pgtype.Int8 {
	if v.All {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: v.UserID, Valid: true}
}

// OrganizationGrants lists the connected apps of the organization the viewer
// may see, most recently used first.
func (s *Service) OrganizationGrants(ctx context.Context, v Viewer, limit, offset int32) ([]model.OrganizationGrant, int64, error) {
	rows, err := s.q.ListMCPOAuthOrganizationGrants(ctx, db.ListMCPOAuthOrganizationGrantsParams{
		OrganizationID: int8Of(v.Org), UserID: v.member(), RowLimit: limit, RowOffset: offset,
	})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountMCPOAuthOrganizationGrants(ctx, db.CountMCPOAuthOrganizationGrantsParams{OrganizationID: int8Of(v.Org), UserID: v.member()})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.OrganizationGrant, 0, len(rows))
	for _, r := range rows {
		out = append(out, model.OrganizationGrant{
			UUID: r.Uuid, ClientID: r.ClientID, ClientName: cleanClientName(r.ClientName), Layer: model.LayerOf(r.Resource), Scopes: r.Scopes,
			User:      model.GrantUser{UUID: r.UserUuid, Name: r.UserName, Surname: r.UserSurname, Email: r.UserEmail},
			CreatedAt: r.CreatedAt.Time, LastUsedAt: timePtr(r.LastUsedAt),
		})
	}
	return out, total, nil
}

// GrantActivity is what the agent of a connection did, newest first. A
// connection of another organization, or of another member for a viewer who
// is not an admin, is ErrNotFound. Revoked connections keep their history.
func (s *Service) GrantActivity(ctx context.Context, v Viewer, id uuid.UUID, limit, offset int32) ([]model.GrantActivity, int64, error) {
	g, err := s.q.GetMCPOAuthOrganizationGrant(ctx, db.GetMCPOAuthOrganizationGrantParams{OrganizationID: int8Of(v.Org), Uuid: id, UserID: v.member()})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q.ListMCPGrantActivity(ctx, db.ListMCPGrantActivityParams{OrganizationID: v.Org, GrantUuid: pgtype.UUID{Bytes: id, Valid: true}, RowLimit: limit, RowOffset: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountMCPGrantActivity(ctx, db.CountMCPGrantActivityParams{OrganizationID: v.Org, GrantUuid: pgtype.UUID{Bytes: id, Valid: true}})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.GrantActivity, 0, len(rows))
	for _, r := range rows {
		var p struct {
			Tool       string  `json:"tool"`
			Result     string  `json:"result"`
			Code       *string `json:"code"`
			DurationMS int64   `json:"duration_ms"`
			Arguments  any     `json:"arguments"`
		}
		_ = json.Unmarshal(r.Payload, &p)
		out = append(out, model.GrantActivity{Source: r.Source, At: r.CreatedAt.Time, Tool: p.Tool, Result: p.Result, Code: p.Code, DurationMS: p.DurationMS, Arguments: p.Arguments})
	}
	if g.UserID.Int64 != v.UserID {
		// An admin read somebody else's agent history.
		s.record(ctx, v.Actor, v.Org, model.ActionActivityViewed, "mcp_oauth_grants", g.Uuid, map[string]any{"client_id": g.ClientID})
	}
	return out, total, nil
}

// RevokeOrganizationGrant disconnects an app of the organization: the
// viewer's own, or any member's for an admin. Its tokens stop working at once.
func (s *Service) RevokeOrganizationGrant(ctx context.Context, v Viewer, id uuid.UUID) error {
	var g db.RevokeMCPOAuthOrganizationGrantRow
	err := s.inTx(ctx, func(q *db.Queries) error {
		var err error
		g, err = q.RevokeMCPOAuthOrganizationGrant(ctx, db.RevokeMCPOAuthOrganizationGrantParams{Uuid: id, OrganizationID: int8Of(v.Org), UserID: v.member()})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return q.RevokeMCPOAuthGrantTokens(ctx, g.ID)
	})
	if err != nil {
		return err
	}
	payload := map[string]any{"client_id": g.ClientID, "client_name": g.ClientName, "resource": g.Resource}
	if g.UserID.Int64 != v.UserID {
		payload["by_admin"] = true
	}
	s.record(ctx, v.Actor, v.Org, model.ActionGrantRevoked, "mcp_oauth_grants", g.Uuid, payload)
	return nil
}
