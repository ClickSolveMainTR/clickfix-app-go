package handler

import (
	"net/http"
	"strconv"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// Audit serves the append-only audit log (TMS-11).
type Audit struct{ svc *usecase.Audit }

// NewAudit builds the handler.
func NewAudit(svc *usecase.Audit) *Audit { return &Audit{svc: svc} }

// List serves GET /v1/work/audit.
func (h *Audit) List(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	if banned := apiquery.ForbiddenParams(values); len(banned) > 0 {
		response.ValidationError(w, r, []response.Detail{{Field: banned[0], Message: "use limit/offset/max_seq", Code: "forbidden"}})
		return
	}
	var maxSeq *int64
	if raw := values.Get("max_seq"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			response.ValidationError(w, r, []response.Detail{{Field: "max_seq", Message: "max_seq must be a positive number", Code: "invalid"}})
			return
		}
		maxSeq = &n
	}
	q := apiquery.Parse(values)
	org, user := caller(r)
	items, total, err := h.svc.List(r.Context(), org, user, maxSeq, q.Limit, q.Offset)
	if err != nil {
		response.InternalErr(w, r, err, "")
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Verify serves GET /v1/work/audit/verify.
func (h *Audit) Verify(w http.ResponseWriter, r *http.Request) {
	org, user := caller(r)
	out, err := h.svc.Verify(r.Context(), org, user)
	if err != nil {
		response.InternalErr(w, r, err, "")
		return
	}
	response.JSON(w, r, http.StatusOK, out)
}
