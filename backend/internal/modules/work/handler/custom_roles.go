package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// ListCustom serves GET /v1/work/departments/{uuid}/roles.
func (h *Roles) ListCustom(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	_, user := caller(r)
	items, total, err := h.svc.ListCustom(r.Context(), orgctx.Must(r.Context()), user, id, q.Limit, q.Offset)
	if err != nil {
		writeRoleError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// CustomMeta serves GET /v1/work/departments/{uuid}/roles/meta.
func (h *Roles) CustomMeta(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	out, err := h.svc.CustomMeta(r.Context(), orgctx.Must(r.Context()), user, id)
	if err != nil {
		writeRoleError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// CreateCustom serves POST /v1/work/departments/{uuid}/roles.
func (h *Roles) CreateCustom(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.CustomRoleInput
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	out, err := h.svc.CreateCustom(r.Context(), orgctx.Must(r.Context()), user, id, in)
	if err != nil {
		writeRoleError(w, r, err)
		return
	}
	h.recordCustom(r, "created", out.UUID, map[string]any{"department_uuid": id.String(), "permissions": out.Permissions})
	response.JSON(w, r, http.StatusCreated, out)
}

// GetCustom serves GET /v1/work/roles/{uuid}.
func (h *Roles) GetCustom(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	out, err := h.svc.GetCustom(r.Context(), orgctx.Must(r.Context()), user, id)
	if err != nil {
		writeRoleError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// PatchCustom serves PATCH /v1/work/roles/{uuid}.
func (h *Roles) PatchCustom(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.CustomRoleInput
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	out, changed, err := h.svc.UpdateCustom(r.Context(), orgctx.Must(r.Context()), user, id, in)
	if err != nil {
		writeRoleError(w, r, err)
		return
	}
	if changed {
		h.recordCustom(r, "updated", id, map[string]any{"permissions": out.Permissions})
	}
	response.JSON(w, r, http.StatusOK, out)
}

// DeleteCustom serves DELETE /v1/work/roles/{uuid}.
func (h *Roles) DeleteCustom(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	if err := h.svc.DeleteCustom(r.Context(), orgctx.Must(r.Context()), user, id); err != nil {
		writeRoleError(w, r, err)
		return
	}
	h.recordCustom(r, "deleted", id, map[string]any{})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Roles) recordCustom(r *http.Request, action string, id uuid.UUID, payload map[string]any) {
	p := authctx.MustPrincipal(r.Context())
	h.activity.Record(r.Context(), &p.UserInternal, model.CustomRoles+"."+action, model.CustomRoles, &id, payload, r)
}
