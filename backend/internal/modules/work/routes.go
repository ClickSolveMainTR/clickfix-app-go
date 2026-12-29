// Package work wires the work management module (/v1/work).
package work

import (
	"errors"
	"net/http"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/middleware"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/authctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/jwt"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
)

// RegisterRoutes mounts the work module routes.
// A nil resolver (tenancy off) mounts nothing. Without access (tests) the
// overview does not say what the caller may do.
func RegisterRoutes(
	mux *http.ServeMux,
	svc *usecase.Service,
	access *usecase.Access,
	tokens *jwt.Manager,
	loader middleware.IdentityLoader,
	resolver orgctx.Resolver,
) {
	if resolver == nil {
		return
	}
	overview := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, err := svc.Overview(r.Context(), orgctx.Must(r.Context()))
		if err == nil && access != nil {
			scope := orgctx.Must(r.Context())
			out.CanCreateProjects, out.CanManageRoles, err = access.May(r.Context(), scope, authctx.MustPrincipal(r.Context()).UserInternal)
			if err == nil {
				out.NeedsDepartment, err = access.NeedsDepartment(r.Context(), scope.ID)
			}
		}
		if err != nil {
			if errors.Is(err, entitlement.ErrDenied) {
				response.NotFound(w, r, "")
				return
			}
			response.InternalErr(w, r, err, "")
			return
		}
		response.JSON(w, r, http.StatusOK, out)
	})

	mux.Handle("GET /v1/work", middleware.Chain(
		overview,
		middleware.Authenticate(tokens, loader),
		middleware.RequireOrganization(resolver),
		moduleGate(svc),
		middleware.RequireTenantPermission(rbac.PermTenantWorkAccess),
	))
}

// moduleGate answers 404 when the organization has the work module off. Every
// work route passes here, so it also notes the client for the audit log.
func moduleGate(svc *usecase.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := svc.Gate(r.Context(), orgctx.Must(r.Context()).ID); err != nil {
				if errors.Is(err, entitlement.ErrDenied) {
					response.NotFound(w, r, "")
					return
				}
				response.InternalErr(w, r, err, "")
				return
			}
			next.ServeHTTP(w, audit.WithClient(r))
		})
	}
}
