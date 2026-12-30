package handler

import (
	"errors"
	"net/http"
	"slices"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/apibridge"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// MCPApprovals serves the panel side of MCP approvals (TMS-66, TMS-70).
type MCPApprovals struct {
	svc      *usecase.MCPApprovals
	activity *activity.Recorder
}

// NewMCPApprovals builds the handler.
func NewMCPApprovals(svc *usecase.MCPApprovals, rec *activity.Recorder) *MCPApprovals {
	return &MCPApprovals{svc: svc, activity: rec}
}

// MCPApprovalPanelOnly keeps out everything that is not the person in their
// own panel session: calls through the API bridge (an MCP tool or another
// integration could otherwise approve itself), support staff and somebody
// signed in as another person.
func MCPApprovalPanelOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, bridged := apibridge.Caller(r.Context())
		if bridged || orgctx.Must(r.Context()).Support || authctx.MustPrincipal(r.Context()).ImpersonatorUserID != nil {
			writeMCPApprovalError(w, r, model.ErrMCPApprovalPanelOnly)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// List serves GET /v1/work/mcp-approvals: the caller's own requests.
func (h *MCPApprovals) List(w http.ResponseWriter, r *http.Request) {
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	status := r.URL.Query().Get("status")
	if status != "" && !slices.Contains(model.MCPApprovalStates, status) {
		response.ValidationError(w, r, []response.Detail{{Field: "status", Message: "pending, approved, rejected, used or expired", Code: "invalid"}})
		return
	}
	org, user := caller(r)
	items, total, err := h.svc.List(r.Context(), org, user, model.MCPApprovalFilter{Status: status, Limit: q.Limit, Offset: q.Offset})
	if err != nil {
		writeMCPApprovalError(w, r, err)
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Approve serves POST /v1/work/mcp-approvals/{uuid}/approve.
func (h *MCPApprovals) Approve(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Approve(r.Context(), org, user, id)
	h.changed(w, r, "approved", out, err)
}

// Reject serves POST /v1/work/mcp-approvals/{uuid}/reject.
func (h *MCPApprovals) Reject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r, "uuid")
	if !ok {
		return
	}
	var in model.MCPApprovalRejection
	if !decodeOptional(w, r, &in) {
		return
	}
	org, user := caller(r)
	out, err := h.svc.Reject(r.Context(), org, user, id, in)
	h.changed(w, r, "rejected", out, err)
}

func (h *MCPApprovals) changed(w http.ResponseWriter, r *http.Request, action string, out model.MCPApproval, err error) {
	if err != nil {
		writeMCPApprovalError(w, r, err)
		return
	}
	_, user := caller(r)
	e := usecase.MCPApprovalAudit(user, action, out.UUID, out.Kind, out.Tool)
	h.activity.Record(r.Context(), &user, e.Action, e.Resource, &e.ResourceUUID, e.Payload, r)
	response.JSON(w, r, http.StatusOK, out)
}

func writeMCPApprovalError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, model.ErrMCPApprovalNotFound):
		response.NotFound(w, r, err.Error())
	case errors.Is(err, model.ErrMCPApprovalPanelOnly):
		response.Error(w, r, http.StatusForbidden, "WORK_MCP_APPROVAL_PANEL_ONLY", err.Error())
	case errors.Is(err, model.ErrMCPApprovalDecided):
		response.Conflict(w, r, "WORK_MCP_APPROVAL_DECIDED", err.Error())
	default:
		writeError(w, r, err)
		return
	}
	response.RecordFailure(w, err)
}
