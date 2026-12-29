package handler

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	orgaudit "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/apiquery"
	"github.com/furkanmeclis/clickfix-app-go/backend/pkg/response"
	"github.com/google/uuid"
)

// Audit serves the append-only audit log (TMS-11).
type Audit struct{ svc *usecase.Audit }

// NewAudit builds the handler.
func NewAudit(svc *usecase.Audit) *Audit { return &Audit{svc: svc} }

// auditSlug is what a resource or action filter may look like. Filters are
// written to the log, which cannot be cleaned, so free text is refused.
var auditSlug = regexp.MustCompile(`^work(\.[a-z_]{1,40}){1,3}$`)

// maxAuditValues bounds one filter.
const maxAuditValues = 100

// List serves GET /v1/work/audit.
func (h *Audit) List(w http.ResponseWriter, r *http.Request) {
	f, ok := auditFilter(w, r)
	if !ok {
		return
	}
	q := apiquery.Parse(r.URL.Query())
	org, user := caller(r)
	items, total, err := h.svc.List(r.Context(), org, user, f, q.Limit, q.Offset)
	if err != nil {
		response.InternalErr(w, r, err, "")
		return
	}
	response.JSON(w, r, http.StatusOK, apiquery.NewPage(items, total, q.Limit, q.Offset))
}

// Facets serves GET /v1/work/audit/facets.
func (h *Audit) Facets(w http.ResponseWriter, r *http.Request) {
	org, _ := caller(r)
	items, err := h.svc.Facets(r.Context(), org)
	if err != nil {
		response.InternalErr(w, r, err, "")
		return
	}
	response.JSON(w, r, http.StatusOK, map[string]any{"items": items})
}

// Export serves GET /v1/work/audit/export: the filtered records as CSV, newest
// first. The export is on record before the first byte is sent.
func (h *Audit) Export(w http.ResponseWriter, r *http.Request) {
	f, ok := auditFilter(w, r)
	if !ok {
		return
	}
	org, user := caller(r)
	items, _, err := h.svc.Export(r.Context(), org, user, f)
	if err != nil {
		response.InternalErr(w, r, err, "")
		return
	}
	name := fmt.Sprintf("work-audit-%s-%s.csv", orgctx.Must(r.Context()).Slug, time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte("\xEF\xBB\xBF")) // BOM: Excel opens UTF-8 correctly
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{
		"seq", "created_at", "actor_type", "actor_uuid", "actor_email", "actor_name", "impersonator_uuid", "via_support",
		"client", "request_id", "action", "resource", "resource_uuid", "payload", "hash",
	})
	text := func(id *uuid.UUID) string {
		if id == nil {
			return ""
		}
		return id.String()
	}
	for _, e := range items {
		payload, _ := json.Marshal(e.Payload)
		_ = cw.Write([]string{
			strconv.FormatInt(e.Seq, 10), e.CreatedAt.Format(time.RFC3339Nano), e.Actor.Type, text(e.Actor.UUID), orgaudit.CSVSafe(e.Actor.Email),
			orgaudit.CSVSafe(strings.TrimSpace(e.Actor.Name + " " + e.Actor.Surname)), text(e.ImpersonatorUUID), strconv.FormatBool(e.ViaSupport),
			e.Client, orgaudit.CSVSafe(e.RequestID), e.Action, e.Resource, text(e.ResourceUUID), orgaudit.CSVSafe(string(payload)), e.Hash,
		})
	}
	cw.Flush()
}

// auditFilter reads the filters of the list and the export; on a bad one it
// answers and returns false.
func auditFilter(w http.ResponseWriter, r *http.Request) (f model.AuditFilter, ok bool) {
	values := r.URL.Query()
	invalid := func(field, message, code string) (model.AuditFilter, bool) {
		response.ValidationError(w, r, []response.Detail{{Field: field, Message: message, Code: code}})
		return model.AuditFilter{}, false
	}
	if banned := apiquery.ForbiddenParams(values); len(banned) > 0 {
		return invalid(banned[0], "use limit/offset/max_seq", "forbidden")
	}
	if raw := values.Get("max_seq"); raw != "" {
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 1 {
			return invalid("max_seq", "max_seq must be a positive number", "invalid")
		}
		f.MaxSeq = &n
	}
	actors := apiquery.SplitCSV(values.Get("actor"))
	for _, raw := range actors {
		id, err := uuid.Parse(raw)
		if err != nil || len(actors) > maxAuditValues {
			return invalid("actor", "actor must be user uuids", "invalid")
		}
		f.Actors = append(f.Actors, id)
	}
	for key, dst := range map[string]*[]string{"resource": &f.Resources, "action": &f.Actions} {
		slugs := apiquery.SplitCSV(values.Get(key))
		if len(slugs) > maxAuditValues || slices.ContainsFunc(slugs, func(s string) bool { return !auditSlug.MatchString(s) }) {
			return invalid(key, key+" must be slugs like work.tasks", "invalid")
		}
		if len(slugs) > 0 {
			*dst = slugs
		}
	}
	for key, dst := range map[string]**time.Time{"from": &f.From, "to": &f.To} {
		if raw := values.Get(key); raw != "" {
			t, err := orgaudit.ParseTime(raw, key == "to")
			if err != nil {
				return invalid(key, key+" must be RFC 3339 or YYYY-MM-DD", "invalid")
			}
			*dst = &t
		}
	}
	if f.From != nil && f.To != nil && !f.To.After(*f.From) {
		return invalid("to", "to must be after from", "invalid")
	}
	if raw := values.Get("hide_reads"); raw != "" {
		hide, err := strconv.ParseBool(raw)
		if err != nil {
			return invalid("hide_reads", "hide_reads must be true or false", "invalid")
		}
		f.HideReads = hide
	}
	return f, true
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
