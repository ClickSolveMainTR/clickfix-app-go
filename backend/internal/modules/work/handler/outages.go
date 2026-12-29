package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// Outages serves the outage request setting of a project (TMS-59).
type Outages struct{ svc *usecase.Outages }

// NewOutages builds the handler.
func NewOutages(svc *usecase.Outages) *Outages { return &Outages{svc: svc} }

// Get serves GET /v1/work/projects/{uuid}/outage-requests.
func (h *Outages) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	setting, err := h.svc.Setting(r.Context(), org, user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"setting": setting})
}

// Put serves PUT /v1/work/projects/{uuid}/outage-requests.
func (h *Outages) Put(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.OutageSettingInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	setting, err := h.svc.Put(r.Context(), org, user, id, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"setting": setting})
}

// Delete serves DELETE /v1/work/projects/{uuid}/outage-requests.
func (h *Outages) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	if err := h.svc.Delete(r.Context(), org, user, id); err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"deleted": true})
}
