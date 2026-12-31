package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Code serves the code map of projects (CF-292).
type Code struct {
	svc      *usecase.Code
	activity *activity.Recorder
}

// NewCode builds the handler.
func NewCode(svc *usecase.Code, rec *activity.Recorder) *Code { return &Code{svc: svc, activity: rec} }

// GetSettings serves GET /v1/work/code/settings.
func (h *Code) GetSettings(w http.ResponseWriter, r *http.Request) {
	out, err := h.svc.Settings(r.Context(), orgctx.Must(r.Context()))
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// PutSettings serves PUT /v1/work/code/settings.
func (h *Code) PutSettings(w http.ResponseWriter, r *http.Request) {
	var in model.CodeSettingsInput
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	org := orgctx.Must(r.Context())
	out, changed, err := h.svc.SaveSettings(r.Context(), org, user, in)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	if changed && h.activity != nil {
		h.activity.Record(r.Context(), &user, model.ConfigResource+".updated", model.ConfigResource, &org.UUID, map[string]any{
			"scope": authz.TypeOrganization, "kind": "code_map", "enabled": out.Enabled,
		}, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// Map serves GET /v1/work/projects/{uuid}/code-map.
func (h *Code) Map(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Map(r.Context(), org, user, id)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// LinkRepository serves PUT /v1/work/projects/{uuid}/code-map/repository.
func (h *Code) LinkRepository(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.CodeRepositoryInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.LinkRepository(r.Context(), org, user, id, in)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	h.record(r, user, "code_repository_linked", &id, map[string]any{"repository": out.Repository, "branch": out.Branch})
	response.JSON(w, r, http.StatusOK, out)
}

// UnlinkRepository serves DELETE /v1/work/projects/{uuid}/code-map/repository.
func (h *Code) UnlinkRepository(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.UnlinkRepository(r.Context(), org, user, id); err != nil {
		writeCodeError(w, r, err)
		return
	}
	h.record(r, user, "code_repository_unlinked", &id, map[string]any{})
	response.JSON(w, r, http.StatusOK, map[string]any{"deleted": true})
}

// Extract serves POST /v1/work/projects/{uuid}/code-map/extract.
func (h *Code) Extract(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Extract(r.Context(), org, user, id)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	payload := map[string]any{"added": out.Added, "updated": out.Updated, "removed": out.Removed, "kept": out.Kept}
	if out.Repository != nil {
		payload["repository"], payload["commit"] = out.Repository.Repository, out.Repository.Commit
	}
	h.record(r, user, "code_map_extracted", &id, payload)
	response.JSON(w, r, http.StatusOK, out)
}

// CreateModule serves POST /v1/work/projects/{uuid}/code-modules.
func (h *Code) CreateModule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.CodeModuleInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.CreateModule(r.Context(), org, user, id, in)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	h.module(r, user, "created", out.UUID, map[string]any{"project_uuid": id.String(), "name": out.Name})
	response.JSON(w, r, http.StatusCreated, out)
}

// UpdateModule serves PATCH /v1/work/code-modules/{uuid}.
func (h *Code) UpdateModule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.CodeModuleInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, changed, err := h.svc.UpdateModule(r.Context(), org, user, id, in)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	if changed {
		h.module(r, user, "updated", id, map[string]any{"name": out.Name})
	}
	response.JSON(w, r, http.StatusOK, out)
}

// DeleteModule serves DELETE /v1/work/code-modules/{uuid}.
func (h *Code) DeleteModule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	name, err := h.svc.DeleteModule(r.Context(), org, user, id)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	h.module(r, user, "deleted", id, map[string]any{"name": name})
	response.JSON(w, r, http.StatusOK, map[string]any{"deleted": true})
}

// TaskModule serves GET /v1/work/tasks/{uuid}/code-module.
func (h *Code) TaskModule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.TaskModule(r.Context(), org, user, id)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// SetTaskModule serves PUT /v1/work/tasks/{uuid}/code-module.
func (h *Code) SetTaskModule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.CodeModuleChoice
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.SetTaskModule(r.Context(), org, user, id, in)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	if h.activity != nil {
		h.activity.Record(r.Context(), &user, model.TaskResource+".code_module_set", model.TaskResource, &id, map[string]any{"module_uuid": moduleUUID(out)}, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

// RequestModule serves GET /v1/work/requests/{uuid}/code-module.
func (h *Code) RequestModule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	_, user := caller(r)
	out, err := h.svc.RequestModule(r.Context(), orgctx.Must(r.Context()), user, id)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// SetRequestModule serves PUT /v1/work/requests/{uuid}/code-module.
func (h *Code) SetRequestModule(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.CodeModuleChoice
	if !decode(w, r, &in) {
		return
	}
	_, user := caller(r)
	out, err := h.svc.SetRequestModule(r.Context(), orgctx.Must(r.Context()), user, id, in)
	if err != nil {
		writeCodeError(w, r, err)
		return
	}
	if h.activity != nil {
		h.activity.Record(r.Context(), &user, model.RequestResource+".code_module_set", model.RequestResource, &id, map[string]any{"module_uuid": moduleUUID(out)}, r)
	}
	response.JSON(w, r, http.StatusOK, out)
}

func (h *Code) record(r *http.Request, user int64, action string, project *uuid.UUID, payload map[string]any) {
	if h.activity != nil {
		h.activity.Record(r.Context(), &user, model.Resource+"."+action, model.Resource, project, payload, r)
	}
}

func (h *Code) module(r *http.Request, user int64, action string, id uuid.UUID, payload map[string]any) {
	if h.activity != nil {
		h.activity.Record(r.Context(), &user, model.CodeModuleResource+"."+action, model.CodeModuleResource, &id, payload, r)
	}
}

// moduleUUID is what the audit log records of a choice: the uuid, or null.
func moduleUUID(out model.CodeModuleOf) any {
	if out.Module == nil {
		return nil
	}
	return out.Module.UUID.String()
}

func writeCodeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrCodeMapDisabled):
		// Off, the code map is not there at all.
		response.RecordFailure(w, err)
		response.Error(w, r, http.StatusNotFound, "WORK_CODE_MAP_DISABLED", err.Error())
	case errors.Is(err, model.ErrCodeRepositoryNotFound), errors.Is(err, model.ErrCodeModuleNotFound):
		response.RecordFailure(w, err)
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrCodeModuleTaken):
		response.RecordFailure(w, err)
		taken(w, r, "name", err)
	case errors.Is(err, model.ErrCodeAppNotInstalled):
		response.RecordFailure(w, err)
		response.Error(w, r, http.StatusUnprocessableEntity, "WORK_CODE_APP_NOT_INSTALLED", err.Error())
	case errors.Is(err, model.ErrCodeRepositoryUnreadable):
		response.RecordFailure(w, err)
		response.Error(w, r, http.StatusUnprocessableEntity, "WORK_CODE_REPOSITORY_UNREADABLE", err.Error())
	case errors.Is(err, model.ErrCodeAppUnavailable):
		response.RecordFailure(w, err)
		response.ServiceUnavailable(w, r, "WORK_CODE_APP_UNAVAILABLE", err.Error())
	default:
		writeRequestsError(w, r, err)
	}
}
