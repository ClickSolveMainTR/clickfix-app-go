package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// GetSLA serves GET /v1/work/projects/{uuid}/sla-policy (TMS-52).
func (h *Projects) GetSLA(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.SLA(r.Context(), org, user, id)
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}

// PutSLA serves PUT /v1/work/projects/{uuid}/sla-policy.
func (h *Projects) PutSLA(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.ProjectSLAInput
	if !decode(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, payload, err := h.svc.SetSLA(r.Context(), org, user, id, in)
	if payload != nil {
		h.record(r, "sla_policy_set", id, payload)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}
