// Package handler serves the /v1/work routes.
package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/bulkengine"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/resourcemeta"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Projects serves /v1/work/projects (TMS-20).
type Projects struct {
	svc      *usecase.Projects
	activity *activity.Recorder
}

// NewProjects builds the handler.
func NewProjects(svc *usecase.Projects, rec *activity.Recorder) *Projects {
	return &Projects{svc: svc, activity: rec}
}

// ProjectsMeta is the table contract of GET /v1/work/projects.
func ProjectsMeta() resourcemeta.ResourceMeta {
	return resourcemeta.ResourceMeta{
		Resource:         model.Resource,
		DefaultSort:      "name",
		DefaultFields:    []string{"key", "name", "owner_department", "privacy", "updated_at"},
		Capabilities:     resourcemeta.Capabilities{Create: true, Read: true, Update: true, Search: true, Filter: true},
		SearchableFields: []string{"name", "key"},
		SortableFields:   []string{},
		FilterableFields: []string{"archived", "department"},
		Columns: []resourcemeta.Column{
			{Key: "key", LabelKey: "work.projects.columns.key", Type: resourcemeta.ColumnTypeString, DefaultVisible: true},
			{Key: "name", LabelKey: "work.projects.columns.name", Type: resourcemeta.ColumnTypeString, DefaultVisible: true},
			{Key: "owner_department", LabelKey: "work.projects.columns.owner_department", Type: resourcemeta.ColumnTypeString, DefaultVisible: true},
			{Key: "privacy", LabelKey: "work.projects.columns.privacy", Type: resourcemeta.ColumnTypeEnum, DefaultVisible: true},
			{Key: "updated_at", LabelKey: "work.projects.columns.updated_at", Type: resourcemeta.ColumnTypeDatetime, DefaultVisible: true},
		},
		Filters:     []resourcemeta.Filter{},
		Includes:    []string{},
		BulkActions: []bulkengine.BulkActionDef{},
	}
}

// Meta serves GET /v1/work/projects/meta.
func (h *Projects) Meta(w http.ResponseWriter, r *http.Request) {
	response.JSON(w, r, http.StatusOK, ProjectsMeta())
}

// caller is the organization and user of the request.
func caller(r *http.Request) (org, user int64) {
	return orgctx.Must(r.Context()).ID, authctx.MustPrincipal(r.Context()).UserInternal
}

// List serves GET /v1/work/projects.
func (h *Projects) List(w http.ResponseWriter, r *http.Request) {
	f, ok := projectFilter(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.List(r.Context(), org, user, f)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, f.Limit, f.Offset))
}

// projectFilter reads the filters of the list and the export; on a bad one it
// answers and returns false.
func projectFilter(w http.ResponseWriter, r *http.Request) (f model.ProjectFilter, ok bool) {
	q, ok := listQuery(w, r)
	if !ok {
		return f, false
	}
	values := r.URL.Query()
	f = model.ProjectFilter{Limit: q.Limit, Offset: q.Offset, Q: q.Q, Archived: values.Get("archived") == "true"}
	if raw := values.Get("department"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			response.ValidationError(w, r, []response.Detail{{Field: "department", Message: "department must be a uuid", Code: "invalid"}})
			return f, false
		}
		f.Department = &id
	}
	return f, true
}

// Create serves POST /v1/work/projects.
func (h *Projects) Create(w http.ResponseWriter, r *http.Request) {
	var in model.ProjectInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	p, err := h.svc.Create(r.Context(), org, user, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "created", p.UUID, map[string]any{"key": p.Key, "ai_enabled": p.EffectiveAIEnabled})
	response.JSON(w, r, http.StatusCreated, p)
}

// Get serves GET /v1/work/projects/{uuid}.
func (h *Projects) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	p, err := h.svc.Get(r.Context(), org, user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, p)
}

// Patch serves PATCH /v1/work/projects/{uuid}.
func (h *Projects) Patch(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.ProjectInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	p, err := h.svc.Update(r.Context(), org, user, id, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "updated", id, map[string]any{"key": p.Key, "ai_enabled": p.EffectiveAIEnabled})
	response.JSON(w, r, http.StatusOK, p)
}

// Archive serves POST /v1/work/projects/{uuid}/archive.
func (h *Projects) Archive(w http.ResponseWriter, r *http.Request) { h.setArchived(w, r, true) }

// Unarchive serves POST /v1/work/projects/{uuid}/unarchive.
func (h *Projects) Unarchive(w http.ResponseWriter, r *http.Request) { h.setArchived(w, r, false) }

func (h *Projects) setArchived(w http.ResponseWriter, r *http.Request, archived bool) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	p, changed, err := h.svc.SetArchived(r.Context(), org, user, id, archived)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if changed {
		action := "unarchived"
		if archived {
			action = "archived"
		}
		h.record(r, action, id, map[string]any{"key": p.Key})
	}
	response.JSON(w, r, http.StatusOK, p)
}

// Members serves GET /v1/work/projects/{uuid}/members.
func (h *Projects) Members(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.Members(r.Context(), org, user, id, q.Limit, q.Offset)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// PutMember serves PUT /v1/work/projects/{uuid}/members/{userUuid}.
func (h *Projects) PutMember(w http.ResponseWriter, r *http.Request) {
	id, member, ok := pathPair(w, r, "userUuid")
	if !ok {
		return
	}
	var in model.MemberInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	window, changed, err := h.svc.SetMember(r.Context(), org, user, id, member, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if changed {
		h.record(r, "member_set", id, usecase.WithWindow(map[string]any{"user_uuid": member.String(), "role": in.Role}, window))
	}
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "member"})
}

// DeleteMember serves DELETE /v1/work/projects/{uuid}/members/{userUuid}.
func (h *Projects) DeleteMember(w http.ResponseWriter, r *http.Request) {
	id, member, ok := pathPair(w, r, "userUuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.RemoveMember(r.Context(), org, user, id, member); err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "member_removed", id, map[string]any{"user_uuid": member.String()})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

// PutDepartments serves PUT /v1/work/projects/{uuid}/departments.
func (h *Projects) PutDepartments(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.DepartmentsInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	p, err := h.svc.SetDepartments(r.Context(), org, user, id, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "departments_set", id, map[string]any{"department_uuids": in.DepartmentUUIDs})
	response.JSON(w, r, http.StatusOK, p)
}

// CreateEnvironment serves POST /v1/work/projects/{uuid}/environments.
func (h *Projects) CreateEnvironment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.EnvironmentInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	env, err := h.svc.CreateEnvironment(r.Context(), org, user, id, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "environment_created", id, map[string]any{"environment_uuid": env.UUID.String(), "kind": env.Kind})
	response.JSON(w, r, http.StatusCreated, env)
}

// PatchEnvironment serves PATCH /v1/work/projects/{uuid}/environments/{envUuid}.
func (h *Projects) PatchEnvironment(w http.ResponseWriter, r *http.Request) {
	id, envID, ok := pathPair(w, r, "envUuid")
	if !ok {
		return
	}
	var in model.EnvironmentInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	env, err := h.svc.UpdateEnvironment(r.Context(), org, user, id, envID, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "environment_updated", id, map[string]any{"environment_uuid": envID.String()})
	response.JSON(w, r, http.StatusOK, env)
}

// DeleteEnvironment serves DELETE /v1/work/projects/{uuid}/environments/{envUuid}.
func (h *Projects) DeleteEnvironment(w http.ResponseWriter, r *http.Request) {
	id, envID, ok := pathPair(w, r, "envUuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.DeleteEnvironment(r.Context(), org, user, id, envID); err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "environment_deleted", id, map[string]any{"environment_uuid": envID.String()})
	response.JSON(w, r, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Projects) record(r *http.Request, action string, id uuid.UUID, payload map[string]any) {
	if h.activity == nil {
		return
	}
	_, user := caller(r)
	h.activity.Record(r.Context(), &user, model.Resource+"."+action, model.Resource, &id, payload, r)
}

func listQuery(w http.ResponseWriter, r *http.Request, sorts ...string) (apiquery.Query, bool) {
	values := r.URL.Query()
	if banned := apiquery.ForbiddenParams(values); len(banned) > 0 {
		response.ValidationError(w, r, []response.Detail{{Field: banned[0], Message: "use limit/offset/q", Code: "forbidden"}})
		return apiquery.Query{}, false
	}
	q := apiquery.Parse(values)
	switch {
	case len(q.Sort) == 0:
	case len(sorts) == 0:
		response.ValidationError(w, r, []response.Detail{{Field: "sort", Message: "the order of the list is fixed", Code: "forbidden"}})
		return q, false
	case len(q.Sort) > 1 || !slices.Contains(sorts, q.Sort[0].Field):
		response.ValidationError(w, r, []response.Detail{{Field: "sort", Message: "sort by one of " + strings.Join(sorts, ", "), Code: "unknown"}})
		return q, false
	}
	return q, true
}

func pathUUID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		response.BadRequest(w, r, response.CodeValidationError, name+" is not a valid uuid")
		return uuid.Nil, false
	}
	return id, true
}

func pathPair(w http.ResponseWriter, r *http.Request, second string) (project, other uuid.UUID, ok bool) {
	if project, ok = pathUUID(w, r, "uuid"); !ok {
		return project, other, false
	}
	other, ok = pathUUID(w, r, second)
	return project, other, ok
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decoded(w, r, decodeBody(w, r, dst))
}

// decodeOptional is decode for a route whose body may be missing.
func decodeOptional(w http.ResponseWriter, r *http.Request, dst any) bool {
	err := decodeBody(w, r, dst)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return decoded(w, r, err)
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func decoded(w http.ResponseWriter, r *http.Request, err error) bool {
	if err != nil {
		response.BadRequest(w, r, response.CodeValidationError, "Invalid request body")
		return false
	}
	return true
}

// codePermanent answers a request to make permanent access temporary.
const codePermanent = "WORK_ACCESS_PERMANENT"

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	response.RecordFailure(w, err)
	var ve *usecase.ValidationError
	var re *model.ReplacementError
	switch {
	case errors.As(err, &re):
		// field is the uuid of the item, message its name.
		details := make([]response.Detail, 0, len(re.Items))
		for _, it := range re.Items {
			details = append(details, response.Detail{Field: it.UUID.String(), Message: it.Name, Code: "replacement_required"})
		}
		response.ErrorWithDetails(w, r, http.StatusConflict, "WORK_CONFIG_REPLACEMENT_REQUIRED", err.Error(), details)
	case errors.Is(err, model.ErrStoryPointsRequired):
		response.Error(w, r, http.StatusBadRequest, "WORK_STORY_POINTS_REQUIRED", err.Error())
	case errors.Is(err, model.ErrTimeRequired):
		response.Error(w, r, http.StatusBadRequest, "WORK_TIME_REQUIRED", err.Error())
	case errors.As(err, &ve):
		response.ValidationError(w, r, []response.Detail{{Field: ve.Field, Message: ve.Message, Code: ve.Code}})
	case errors.Is(err, model.ErrProjectNotFound), errors.Is(err, model.ErrMemberNotFound), errors.Is(err, model.ErrEnvironmentNotFound), errors.Is(err, model.ErrMonitorNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrForbidden):
		response.Forbidden(w, r, "You do not have the access this needs on the project or department")
	case errors.Is(err, model.ErrKeyTaken):
		taken(w, r, "key", err)
	case errors.Is(err, model.ErrMonitorTaken):
		response.RecordFailure(w, err)
		taken(w, r, "monitor", err)
	case errors.Is(err, model.ErrEnvironmentTaken):
		taken(w, r, "name", err)
	case errors.Is(err, model.ErrArchived):
		response.Conflict(w, r, "PROJECT_ARCHIVED", err.Error())
	case errors.Is(err, model.ErrKeyLocked):
		response.Conflict(w, r, "PROJECT_KEY_LOCKED", err.Error())
	case errors.Is(err, model.ErrPermanentAccess):
		response.Conflict(w, r, codePermanent, err.Error())
	case errors.Is(err, model.ErrLastManager):
		response.Conflict(w, r, "PROJECT_LAST_MANAGER", err.Error())
	default:
		response.InternalErr(w, r, err, "Unexpected server error")
	}
}

func taken(w http.ResponseWriter, r *http.Request, field string, err error) {
	response.ErrorWithDetails(w, r, http.StatusConflict, response.CodeConflict, err.Error(), []response.Detail{{Field: field, Message: err.Error(), Code: "taken"}})
}
