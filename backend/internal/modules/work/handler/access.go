package handler

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// Access serves the access of a member (TMS-14).
type Access struct{ svc *usecase.Access }

// NewAccess builds the handler.
func NewAccess(svc *usecase.Access) *Access { return &Access{svc: svc} }

// accessPage is a page of projects with what counts for all of them.
type accessPage struct {
	apiquery.Page[model.ProjectAccess]
	HasModuleAccess bool `json:"has_module_access"`
}

// Member serves GET /v1/work/members/{userUuid}/access.
func (h *Access) Member(w http.ResponseWriter, r *http.Request) {
	member, ok := pathUUID(w, r, "userUuid")
	if !ok {
		return
	}
	q, ok := listQuery(w, r)
	if !ok {
		return
	}
	p := authctx.MustPrincipal(r.Context())
	out, err := h.svc.Member(r.Context(), orgctx.Must(r.Context()), p.UserInternal, p.UserID == member, member, model.AccessFilter{
		Limit: q.Limit, Offset: q.Offset, Q: q.Q, Archived: r.URL.Query().Get("archived") == "true",
	})
	switch {
	case errors.Is(err, model.ErrAccessForbidden):
		response.Forbidden(w, r, err.Error())
	case errors.Is(err, model.ErrPersonNotFound):
		response.NotFound(w, r, err.Error())
	case err != nil:
		response.InternalErr(w, r, err, "Unexpected server error")
	default:
		response.JSON(w, r, http.StatusOK, accessPage{Page: apiquery.NewPage(out.Items, out.Total, q.Limit, q.Offset), HasModuleAccess: out.HasModuleAccess})
	}
}
