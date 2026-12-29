package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// canReadMonitors is what the uptime monitor endpoints themselves ask for.
func canReadMonitors(r *http.Request) bool {
	org := orgctx.Must(r.Context())
	return org.Has(rbac.PermTenantSchedulesRead) && org.Has(rbac.PermTenantConversationsReadAll)
}

// Monitors serves GET /v1/work/projects/{uuid}/monitors.
func (h *Projects) Monitors(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	items, err := h.svc.Monitors(r.Context(), org, user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// MonitorOptions serves GET /v1/work/projects/{uuid}/monitor-options.
func (h *Projects) MonitorOptions(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	items, err := h.svc.MonitorOptions(r.Context(), org, user, id, canReadMonitors(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// LinkMonitor serves POST /v1/work/projects/{uuid}/environments/{envUuid}/monitors.
func (h *Projects) LinkMonitor(w http.ResponseWriter, r *http.Request) {
	id, env, ok := pathPair(w, r, "envUuid")
	if !ok {
		return
	}
	var in model.EnvironmentMonitorInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	link, err := h.svc.LinkMonitor(r.Context(), org, user, id, env, in, canReadMonitors(r))
	if err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "monitor_linked", id, map[string]any{"monitor_link_uuid": link.UUID.String(), "provider": link.Provider})
	response.JSON(w, r, http.StatusCreated, link)
}

// UnlinkMonitor serves DELETE /v1/work/projects/{uuid}/monitors/{monitorUuid}.
func (h *Projects) UnlinkMonitor(w http.ResponseWriter, r *http.Request) {
	id, link, ok := pathPair(w, r, "monitorUuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.UnlinkMonitor(r.Context(), org, user, id, link); err != nil {
		writeError(w, r, err)
		return
	}
	h.record(r, "monitor_unlinked", id, map[string]any{"monitor_link_uuid": link.String()})
	response.JSON(w, r, http.StatusOK, map[string]any{"deleted": true})
}
