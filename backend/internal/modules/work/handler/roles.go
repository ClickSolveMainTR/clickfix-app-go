// Package handler serves /v1/work.
package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Roles serves the role routes (TMS-8).
type Roles struct {
	svc      *usecase.Roles
	activity *activity.Recorder
}

// NewRoles builds the handler.
func NewRoles(svc *usecase.Roles, rec *activity.Recorder) *Roles {
	return &Roles{svc: svc, activity: rec}
}

// List serves GET /v1/work/scopes/{scope}/{uuid}/roles.
func (h *Roles) List(w http.ResponseWriter, r *http.Request) {
	id, ok := roleUUID(w, r, "uuid")
	if !ok {
		return
	}
	values := r.URL.Query()
	if banned := apiquery.ForbiddenParams(values); len(banned) > 0 {
		response.ValidationError(w, r, []response.Detail{{Field: banned[0], Message: "use limit/offset", Code: "forbidden"}})
		return
	}
	q := apiquery.Parse(values)
	items, total, err := h.svc.List(r.Context(), orgctx.Must(r.Context()), authctx.MustPrincipal(r.Context()).UserInternal, r.PathValue("scope"), id, q.Limit, q.Offset)
	if err != nil {
		writeRoleError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Put serves PUT /v1/work/scopes/{scope}/{uuid}/roles/{role}/{subject}/{subjectUuid}.
func (h *Roles) Put(w http.ResponseWriter, r *http.Request) {
	ref, ok := roleRef(w, r)
	if !ok {
		return
	}
	var in model.RoleInput
	if !decodeOptional(w, r, &in) {
		return
	}
	window, changed, err := h.svc.Grant(r.Context(), orgctx.Must(r.Context()), authctx.MustPrincipal(r.Context()).UserInternal, ref, in.Temporary)
	h.finish(w, r, "work.roles.granted", "granted", ref, window, changed, err)
}

// Delete serves DELETE on the same path as Put.
func (h *Roles) Delete(w http.ResponseWriter, r *http.Request) {
	ref, ok := roleRef(w, r)
	if !ok {
		return
	}
	changed, err := h.svc.Revoke(r.Context(), orgctx.Must(r.Context()), authctx.MustPrincipal(r.Context()).UserInternal, ref)
	h.finish(w, r, "work.roles.revoked", "revoked", ref, authz.Window{}, changed, err)
}

// finish answers a change and records it when something changed.
func (h *Roles) finish(w http.ResponseWriter, r *http.Request, action, status string, ref model.RoleRef, window authz.Window, changed bool, err error) {
	if err != nil {
		writeRoleError(w, r, err)
		return
	}
	if changed {
		p := authctx.MustPrincipal(r.Context())
		h.activity.Record(r.Context(), &p.UserInternal, action, "work.roles", &ref.ScopeUUID, withWindow(map[string]any{
			"scope": ref.Scope, "role": ref.Role, "subject": ref.Subject, "subject_uuid": ref.SubjectUUID.String(),
		}, window), r)
	}
	response.JSON(w, r, http.StatusOK, map[string]string{"status": status})
}

// withWindow adds the start and end of temporary access to an audit payload.
func withWindow(payload map[string]any, window authz.Window) map[string]any {
	if !window.Permanent() {
		payload["starts_at"], payload["expires_at"] = window.StartsAt, window.ExpiresAt
	}
	return payload
}

func roleRef(w http.ResponseWriter, r *http.Request) (model.RoleRef, bool) {
	ref := model.RoleRef{Scope: r.PathValue("scope"), Role: r.PathValue("role"), Subject: r.PathValue("subject")}
	var ok bool
	if ref.ScopeUUID, ok = roleUUID(w, r, "uuid"); !ok {
		return ref, false
	}
	ref.SubjectUUID, ok = roleUUID(w, r, "subjectUuid")
	return ref, ok
}

func roleUUID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		response.BadRequest(w, r, response.CodeValidationError, name+" is not a valid uuid")
		return uuid.Nil, false
	}
	return id, true
}

func writeRoleError(w http.ResponseWriter, r *http.Request, err error) {
	response.RecordFailure(w, err)
	var ve *usecase.ValidationError
	switch {
	case errors.As(err, &ve):
		response.ValidationError(w, r, []response.Detail{{Field: ve.Field, Message: ve.Message, Code: ve.Code}})
	case errors.Is(err, model.ErrPermanentAccess):
		response.Conflict(w, r, codePermanent, err.Error())
	case errors.Is(err, model.ErrScopeNotFound), errors.Is(err, model.ErrSubjectNotFound), errors.Is(err, model.ErrRoleNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrRoleNameTaken):
		taken(w, r, "name", err)
	case errors.Is(err, model.ErrRoleInUse):
		response.Conflict(w, r, "WORK_ROLE_IN_USE", err.Error())
	case errors.Is(err, model.ErrRolesForbidden):
		response.Forbidden(w, r, err.Error())
	default:
		response.InternalErr(w, r, err, "Unexpected server error")
	}
}
