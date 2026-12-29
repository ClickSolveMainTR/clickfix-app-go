package handler

import (
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// ListActivity serves GET /v1/work/tasks/{uuid}/activity.
func (h *Tasks) ListActivity(w http.ResponseWriter, r *http.Request) {
	task, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.Activity(r.Context(), org, user, task, q.Limit, q.Offset)
	if err != nil {
		writeTaskError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}
