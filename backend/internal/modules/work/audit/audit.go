// Package audit writes the append-only audit log of work management (TMS-11):
// one hash chain per organization, which the database lets nobody change. See
// docs/work/denetim.md.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/apibridge"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/reqid"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Clients a change can come from.
const (
	ClientWeb    = "web"
	ClientMobile = "mobile"
	ClientWorker = "worker"
	// ClientMCP: an MCP connection, directly or through the API bridge
	// (TMS-65).
	ClientMCP = "mcp"
)

// Actor is who did it. The zero value is the system.
type Actor struct {
	kind string
	id   int64
}

// User is a user of the panel.
func User(id int64) Actor { return Actor{kind: "user", id: id} }

// Agent is an AI agent.
func Agent(id int64) Actor { return Actor{kind: "agent", id: id} }

// Customer is a portal account.
func Customer(accountID int64) Actor { return Actor{kind: "customer", id: accountID} }

// System is a job that nobody started.
func System() Actor { return Actor{} }

// Entry is one record. The payload refers to people by uuid only.
type Entry struct {
	Actor        Actor
	Action       string
	Resource     string
	ResourceUUID uuid.UUID
	Payload      map[string]any
}

// Append writes entries in the transaction of the change they describe, so
// neither exists without the other. Call it last: until the commit it holds
// the end of the organization's chain, where every other writer waits. A
// transaction that writes for several organizations goes in ascending order.
func Append(ctx context.Context, q *db.Queries, org int64, entries ...Entry) error {
	scope, _ := orgctx.From(ctx)
	principal, _ := authctx.PrincipalFrom(ctx)
	trace := events.AutomationTrace(ctx)
	for _, e := range entries {
		if len(trace) > 0 { // a rule did it for its owner (TMS-28)
			e.Payload = maps.Clone(e.Payload)
			if e.Payload == nil {
				e.Payload = map[string]any{}
			}
			e.Payload["automation_uuid"] = trace[len(trace)-1]
		}
		payload, err := json.Marshal(activity.DropEmails(activity.Scrub(e.Payload)))
		if err != nil {
			return fmt.Errorf("work audit payload: %w", err)
		}
		in := db.InsertWorkAuditEventParams{
			OrganizationID: org, ActorType: "system", ViaSupport: scope.Support, Client: client(ctx), RequestID: reqid.From(ctx),
			Action: e.Action, Resource: e.Resource, ResourceUuid: pgtype.UUID{Bytes: e.ResourceUUID, Valid: e.ResourceUUID != uuid.Nil}, Payload: payload,
		}
		if e.Actor.kind != "" {
			in.ActorType, in.ActorID = e.Actor.kind, pgtype.Int8{Int64: e.Actor.id, Valid: true}
		}
		if id := principal.ImpersonatorUserID; id != nil {
			in.ImpersonatorUserUuid = pgtype.UUID{Bytes: *id, Valid: true}
		}
		if err := q.InsertWorkAuditEvent(ctx, in); err != nil {
			return fmt.Errorf("work audit: %w", err)
		}
	}
	return nil
}

type clientKey struct{}

// WithClient notes which client sent the request. The client says so itself:
// it is a hint, not proof.
func WithClient(r *http.Request) *http.Request {
	name := ClientWeb
	if caller, ok := apibridge.Caller(r.Context()); ok && caller == ClientMCP {
		name = ClientMCP
	} else if strings.HasPrefix(r.UserAgent(), "ClickFixMobile/") {
		name = ClientMobile
	}
	return r.WithContext(context.WithValue(r.Context(), clientKey{}, name))
}

// client is ClientWorker outside of a request, and ClientMCP for code that
// runs on behalf of an MCP connection.
func client(ctx context.Context) string {
	if name, ok := ctx.Value(clientKey{}).(string); ok {
		return name
	}
	if caller, ok := apibridge.Caller(ctx); ok && caller == ClientMCP {
		return ClientMCP
	}
	return ClientWorker
}
