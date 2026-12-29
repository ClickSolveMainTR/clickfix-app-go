package usecase

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	notifmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	portalCodeTTL         = 10 * time.Minute
	portalCodeMaxAttempts = 5
	portalSessionTTL      = 30 * 24 * time.Hour
	portalLoginTemplate   = "work.portal_login_code"
)

// PortalNotifier sends the sign-in code.
type PortalNotifier interface {
	Enqueue(ctx context.Context, in notifmodel.EnqueueInput) ([]notifmodel.Notification, error)
}

// Portal is the portal account use case (TMS-44): customers who sign in to the
// support portal of one organization. They are contacts, not users; a portal
// session is an opaque token of its own and the panel does not know it. There
// is no sign-up: an account exists because the organization created it.
type Portal struct {
	pool     *pgxpool.Pool
	q        *db.Queries
	notifier PortalNotifier
	log      *slog.Logger
}

// NewPortal builds the use case.
func NewPortal(pool *pgxpool.Pool, q *db.Queries, notifier PortalNotifier, log *slog.Logger) *Portal {
	return &Portal{pool: pool, q: q, notifier: notifier, log: log}
}

// List returns the portal accounts of the organization by e-mail.
func (s *Portal) List(ctx context.Context, org int64, f model.PortalAccountFilter) ([]model.PortalAccount, int64, error) {
	contact := pgtype.UUID{}
	if f.Contact != nil {
		contact = pgtype.UUID{Bytes: *f.Contact, Valid: true}
	}
	rows, err := s.q.ListWorkPortalAccounts(ctx, db.ListWorkPortalAccountsParams{OrganizationID: org, ContactUuid: contact, Q: f.Q, LimitCount: f.Limit, OffsetCount: f.Offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.q.CountWorkPortalAccounts(ctx, db.CountWorkPortalAccountsParams{OrganizationID: org, ContactUuid: contact, Q: f.Q})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.PortalAccount, 0, len(rows))
	for _, r := range rows {
		out = append(out, portalAccount(db.GetWorkPortalAccountRow(r)))
	}
	return out, total, nil
}

// Create opens a portal account for a contact.
func (s *Portal) Create(ctx context.Context, org, user int64, in model.PortalAccountInput) (model.PortalAccount, error) {
	role := model.PortalRoleOwn
	if in.Role != nil {
		role = *in.Role
	}
	if err := validPortalRole(role); err != nil {
		return model.PortalAccount{}, err
	}
	var out model.PortalAccount
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		contact, err := q.WorkPortalContact(ctx, db.WorkPortalContactParams{OrganizationID: org, Uuid: in.ContactUUID})
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrPortalContactNotFound
		}
		if err != nil {
			return err
		}
		raw := contact.Email.String
		if in.Email != nil {
			raw = *in.Email
		}
		email, ok := portalEmail(raw)
		if !ok {
			return invalid("email", "invalid", "a valid email is required")
		}
		row, err := q.CreateWorkPortalAccount(ctx, db.CreateWorkPortalAccountParams{
			OrganizationID: org, ContactID: contact.ID, Email: email, Role: role, CreatedBy: pgtype.Int8{Int64: user, Valid: user > 0},
		})
		if err != nil {
			return portalConflict(err)
		}
		if err := portalEvent(ctx, q, events.WorkPortalAccountCreated, org, user, row.ID, row.Uuid, nil); err != nil {
			return err
		}
		full, err := q.GetWorkPortalAccount(ctx, db.GetWorkPortalAccountParams{OrganizationID: org, Uuid: row.Uuid})
		if err != nil {
			return err
		}
		out = portalAccount(full)
		return audit.Append(ctx, q, org, portalAudit(audit.User(user), "created", out.UUID, map[string]any{"contact_uuid": out.Contact.UUID.String(), "role": out.Role}))
	})
	return out, err
}

// Update changes the role or status and returns the changed fields. Disabling
// closes every session and the pending code.
func (s *Portal) Update(ctx context.Context, org, user int64, id uuid.UUID, in model.PortalAccountPatch) (model.PortalAccount, []string, error) {
	if in.Role != nil {
		if err := validPortalRole(*in.Role); err != nil {
			return model.PortalAccount{}, nil, err
		}
	}
	if in.Status != nil && !slices.Contains([]string{model.PortalActive, model.PortalDisabled}, *in.Status) {
		return model.PortalAccount{}, nil, invalid("status", "invalid", "status must be active or disabled")
	}
	var out model.PortalAccount
	var changed []string
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := getPortalAccount(ctx, q, org, id)
		if err != nil {
			return err
		}
		if in.Role != nil && *in.Role != row.Role {
			row.Role, changed = *in.Role, append(changed, "role")
		}
		if in.Status != nil && *in.Status != row.Status {
			row.Status, changed = *in.Status, append(changed, "status")
		}
		out = portalAccount(row)
		if len(changed) == 0 {
			return nil
		}
		if err := q.UpdateWorkPortalAccount(ctx, db.UpdateWorkPortalAccountParams{OrganizationID: org, ID: row.ID, Role: row.Role, Status: row.Status}); err != nil {
			return err
		}
		if row.Status == model.PortalDisabled {
			if err := q.DeleteWorkPortalSessions(ctx, db.DeleteWorkPortalSessionsParams{OrganizationID: org, AccountID: row.ID}); err != nil {
				return err
			}
			if err := q.DeleteWorkPortalCode(ctx, db.DeleteWorkPortalCodeParams{OrganizationID: org, AccountID: row.ID}); err != nil {
				return err
			}
		}
		if err := portalEvent(ctx, q, events.WorkPortalAccountUpdated, org, user, row.ID, row.Uuid, changed); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, portalAudit(audit.User(user), "updated", row.Uuid, map[string]any{"changed_fields": changed, "role": row.Role, "status": row.Status}))
	})
	if err != nil {
		return model.PortalAccount{}, nil, err
	}
	return out, changed, nil
}

// Delete closes the account with its sessions. The contact stays.
func (s *Portal) Delete(ctx context.Context, org, user int64, id uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		row, err := getPortalAccount(ctx, q, org, id)
		if err != nil {
			return err
		}
		n, err := q.DeleteWorkPortalAccount(ctx, db.DeleteWorkPortalAccountParams{OrganizationID: org, ID: row.ID})
		if err != nil {
			return err
		}
		if n == 0 { // a parallel request deleted it
			return model.ErrPortalAccountNotFound
		}
		if err := portalEvent(ctx, q, events.WorkPortalAccountDeleted, org, user, row.ID, row.Uuid, nil); err != nil {
			return err
		}
		return audit.Append(ctx, q, org, portalAudit(audit.User(user), "deleted", row.Uuid, nil))
	})
}

// Organization resolves the organization of a portal address. The scope has
// no member and no permission.
func (s *Portal) Organization(ctx context.Context, slug string) (orgctx.Scope, error) {
	o, err := s.q.WorkPortalOrganization(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		return orgctx.Scope{}, model.ErrPortalNotFound
	}
	if err != nil {
		return orgctx.Scope{}, err
	}
	return orgctx.Scope{ID: o.ID, UUID: o.Uuid, Slug: o.Slug, Name: o.Name, Status: o.Status}, nil
}

// RequestCode mails a sign-in code. Nothing in the result tells whether the
// address has an account; a failed delivery is only logged for that reason.
func (s *Portal) RequestCode(ctx context.Context, scope orgctx.Scope, rawEmail string) error {
	email, ok := portalEmail(rawEmail)
	if !ok {
		return invalid("email", "invalid", "a valid email is required")
	}
	a, err := s.q.WorkPortalLoginAccount(ctx, db.WorkPortalLoginAccountParams{OrganizationID: scope.ID, Email: email})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", n.Int64())
	if err := s.q.SetWorkPortalCode(ctx, db.SetWorkPortalCodeParams{
		OrganizationID: scope.ID, AccountID: a.ID, CodeHash: portalHash(code),
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(portalCodeTTL), Valid: true},
	}); err != nil {
		return err
	}
	name := a.ContactName
	if name == "" {
		name = a.Email
	}
	// No TenantID: like the panel's own codes, this one belongs in no list of
	// the organization, where staff could read it.
	if _, err := s.notifier.Enqueue(ctx, notifmodel.EnqueueInput{
		Channels: []string{notifmodel.ChannelEmail}, Recipient: &a.Email, SecurityEmail: true, Language: portalLanguage(a.Locale),
		TemplateCode: portalLoginTemplate, SourceEvent: portalLoginTemplate,
		TemplateVars: map[string]string{
			"name": name, "code": code, "organization": scope.Name, "expires_minutes": strconv.Itoa(int(portalCodeTTL.Minutes())),
		},
	}); err != nil && s.log != nil {
		s.log.ErrorContext(ctx, "work_portal_code_not_sent", "account_uuid", a.Uuid, "error", err)
	}
	return nil
}

// Verify exchanges a code for a portal session.
func (s *Portal) Verify(ctx context.Context, scope orgctx.Scope, rawEmail, code string) (model.PortalSession, error) {
	email, ok := portalEmail(rawEmail)
	if !ok {
		return model.PortalSession{}, model.ErrPortalCode
	}
	a, err := s.q.WorkPortalLoginAccount(ctx, db.WorkPortalLoginAccountParams{OrganizationID: scope.ID, Email: email})
	if err != nil {
		return model.PortalSession{}, portalCodeError(err)
	}
	stored, err := s.q.SpendWorkPortalCodeAttempt(ctx, db.SpendWorkPortalCodeAttemptParams{OrganizationID: scope.ID, AccountID: a.ID, MaxAttempts: portalCodeMaxAttempts})
	if err != nil {
		return model.PortalSession{}, portalCodeError(err)
	}
	if subtle.ConstantTimeCompare([]byte(portalHash(strings.TrimSpace(code))), []byte(stored)) != 1 {
		return model.PortalSession{}, model.ErrPortalCode
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return model.PortalSession{}, err
	}
	token, expires := hex.EncodeToString(raw), time.Now().UTC().Add(portalSessionTTL)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		// The account row is locked first, as Update does when it disables.
		n, err := q.MarkWorkPortalLogin(ctx, db.MarkWorkPortalLoginParams{OrganizationID: scope.ID, ID: a.ID})
		if err == nil && n == 1 {
			n, err = q.UseWorkPortalCode(ctx, db.UseWorkPortalCodeParams{OrganizationID: scope.ID, AccountID: a.ID, CodeHash: stored})
		}
		if err != nil {
			return err
		}
		if n != 1 { // disabled, or the code was used by a parallel request
			return model.ErrPortalCode
		}
		if err := q.DeleteExpiredWorkPortalSessions(ctx, db.DeleteExpiredWorkPortalSessionsParams{OrganizationID: scope.ID, AccountID: a.ID}); err != nil {
			return err
		}
		if err := q.CreateWorkPortalSession(ctx, db.CreateWorkPortalSessionParams{
			OrganizationID: scope.ID, AccountID: a.ID, TokenHash: portalHash(token), ExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true},
		}); err != nil {
			return err
		}
		return audit.Append(ctx, q, scope.ID, portalAudit(audit.Customer(a.ID), "signed_in", a.Uuid, nil))
	})
	if err != nil {
		return model.PortalSession{}, err
	}
	me, err := s.Me(ctx, scope, token)
	return model.PortalSession{Token: token, ExpiresAt: expires, Account: me}, err
}

// Me returns the customer a portal token belongs to. A token of another
// organization's portal is ErrPortalSession.
func (s *Portal) Me(ctx context.Context, scope orgctx.Scope, token string) (model.PortalMe, error) {
	r, err := s.q.GetWorkPortalSession(ctx, db.GetWorkPortalSessionParams{OrganizationID: scope.ID, TokenHash: portalHash(token)})
	if errors.Is(err, pgx.ErrNoRows) {
		return model.PortalMe{}, model.ErrPortalSession
	}
	if err != nil {
		return model.PortalMe{}, err
	}
	me := model.PortalMe{
		AccountID: r.ID, ContactID: r.ContactID, AccountUUID: r.Uuid, ContactUUID: r.ContactUuid,
		Name: r.ContactName, Email: r.Email, Role: r.Role, Organization: model.PortalOrganization{Slug: scope.Slug, Name: scope.Name},
	}
	if r.CompanyID.Valid {
		me.CompanyID = &r.CompanyID.Int64
	}
	return me, nil
}

// Logout closes one session of the customer.
func (s *Portal) Logout(ctx context.Context, scope orgctx.Scope, me model.PortalMe, token string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.q.WithTx(tx)
		if err := q.DeleteWorkPortalSession(ctx, db.DeleteWorkPortalSessionParams{OrganizationID: scope.ID, TokenHash: portalHash(token)}); err != nil {
			return err
		}
		return audit.Append(ctx, q, scope.ID, portalAudit(audit.Customer(me.AccountID), "signed_out", me.AccountUUID, nil))
	})
}

func portalAudit(actor audit.Actor, action string, account uuid.UUID, payload map[string]any) audit.Entry {
	return audit.Entry{Actor: actor, Action: model.PortalResource + "." + action, Resource: model.PortalResource, ResourceUUID: account, Payload: payload}
}

func getPortalAccount(ctx context.Context, q *db.Queries, org int64, id uuid.UUID) (db.GetWorkPortalAccountRow, error) {
	row, err := q.GetWorkPortalAccount(ctx, db.GetWorkPortalAccountParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrPortalAccountNotFound
	}
	return row, err
}

func portalAccount(r db.GetWorkPortalAccountRow) model.PortalAccount {
	out := model.PortalAccount{
		UUID: r.Uuid, Email: r.Email, Role: r.Role, Status: r.Status, CreatedAt: r.CreatedAt.Time.UTC(),
		Contact: model.PortalContact{UUID: r.ContactUuid, Name: r.ContactName},
	}
	if r.LastLoginAt.Valid {
		t := r.LastLoginAt.Time.UTC()
		out.LastLoginAt = &t
	}
	return out
}

func portalEvent(ctx context.Context, q *db.Queries, name string, org, user, id int64, uid uuid.UUID, changed []string) error {
	ev, err := events.NewDomain(name, org, events.WorkPayload{EntityUUID: uid, ChangedFields: changed})
	if err != nil {
		return err
	}
	if user > 0 { // 0: a customer accepted an invitation
		ev = ev.WithActor(user)
	}
	return outbox.EnqueueQueries(ctx, q, ev.WithEntity("portal_account", &id, &uid))
}

func validPortalRole(role string) error {
	if role != model.PortalRoleOwn && role != model.PortalRoleAll {
		return invalid("role", "invalid", "role must be own or all")
	}
	return nil
}

// portalEmail normalizes a bare address.
func portalEmail(raw string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(raw))
	addr, err := mail.ParseAddress(email)
	return email, err == nil && addr.Address == email && len(email) <= 254
}

// portalLanguage is the e-mail language of a contact.
func portalLanguage(locale pgtype.Text) string {
	if strings.HasPrefix(strings.ToLower(locale.String), "en") {
		return "en"
	}
	return "tr"
}

func portalHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func portalCodeError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return model.ErrPortalCode
	}
	return err
}

func portalConflict(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		switch pg.ConstraintName {
		case "work_portal_accounts_contact_uq":
			return model.ErrPortalContactTaken
		case "work_portal_accounts_email_uq":
			return model.ErrPortalEmailTaken
		}
	}
	return err
}
