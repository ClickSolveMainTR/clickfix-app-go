package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	convrepository "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	notifmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/model"
	orgusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	// Same as the staff invitations of the organization.
	customerInviteTTL    = 7 * 24 * time.Hour
	customerInviteLimit  = 30
	customerInviteWindow = time.Hour
	customerInviteEmail  = "work.portal_invitation"
	maxCustomerName      = 120
)

// InviteLimiter bounds how many invitations an organization sends.
type InviteLimiter interface {
	Allow(ctx context.Context, action, subject string, limit int, window time.Duration) (bool, time.Duration)
}

// Customers is the use case of a project's customers (TMS-45). A project
// manager invites an address; whoever has the link opens the portal account
// of that address and gets the project. The link signs nobody in: that takes a
// code mailed to the address (TMS-44).
type Customers struct {
	projects *Projects
	notifier PortalNotifier
	limiter  InviteLimiter
	baseURL  string
	log      *slog.Logger
}

// NewCustomers builds the use case. baseURL is the address of the web app.
func NewCustomers(projects *Projects, notifier PortalNotifier, limiter InviteLimiter, baseURL string, log *slog.Logger) *Customers {
	return &Customers{projects: projects, notifier: notifier, limiter: limiter, baseURL: strings.TrimRight(baseURL, "/"), log: log}
}

// List returns the customers and open invitations of a project by address.
// Only managers see them: the addresses belong to the contact directory.
func (s *Customers) List(ctx context.Context, org, user int64, project uuid.UUID, limit, offset int32) ([]model.ProjectCustomer, int64, error) {
	p, err := s.projects.load(ctx, org, user, project, authz.CanManage)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.projects.q.ListWorkProjectCustomers(ctx, db.ListWorkProjectCustomersParams{OrganizationID: org, ProjectID: p.ID, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	total, err := s.projects.q.CountWorkProjectCustomers(ctx, db.CountWorkProjectCustomersParams{OrganizationID: org, ProjectID: p.ID})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.ProjectCustomer, 0, len(rows))
	for _, r := range rows {
		c := model.ProjectCustomer{
			UUID: r.Uuid, Email: r.Email, Name: r.ContactName, Role: r.Role, Status: r.AccountStatus,
			ExpiresAt: r.ExpiresAt.Time.UTC(), CreatedAt: r.CreatedAt.Time.UTC(),
		}
		if r.AcceptedAt.Valid {
			t := r.AcceptedAt.Time.UTC()
			c.AcceptedAt = &t
		} else {
			c.Status = invitationStatus(r.ExpiresAt)
		}
		out = append(out, c)
	}
	return out, total, nil
}

// Invite adds an address to the project and mails its link.
func (s *Customers) Invite(ctx context.Context, scope orgctx.Scope, user int64, project uuid.UUID, in model.CustomerInput) (model.ProjectCustomer, error) {
	email, ok := portalEmail(in.Email)
	if !ok {
		return model.ProjectCustomer{}, invalid("email", "invalid", "a valid email is required")
	}
	role := model.PortalRoleOwn
	if in.Role != nil {
		role = *in.Role
	}
	if err := validPortalRole(role); err != nil {
		return model.ProjectCustomer{}, err
	}
	return s.send(ctx, scope, user, project, func(q *db.Queries, p int64, hash string, expires pgtype.Timestamptz) (db.WorkProjectCustomer, error) {
		row, err := q.CreateWorkProjectCustomer(ctx, db.CreateWorkProjectCustomerParams{
			OrganizationID: scope.ID, ProjectID: p, Email: email, Role: role, TokenHash: hash, ExpiresAt: expires,
			InvitedBy: pgtype.Int8{Int64: user, Valid: true},
		})
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.ConstraintName == "work_project_customers_email_uq" {
			err = model.ErrCustomerTaken
		}
		return row, err
	})
}

// Resend mails a new link with a fresh expiry; the old one stops working.
func (s *Customers) Resend(ctx context.Context, scope orgctx.Scope, user int64, project, customer uuid.UUID) (model.ProjectCustomer, error) {
	return s.send(ctx, scope, user, project, func(q *db.Queries, p int64, hash string, expires pgtype.Timestamptz) (db.WorkProjectCustomer, error) {
		row, err := q.RenewWorkProjectInvitation(ctx, db.RenewWorkProjectInvitationParams{
			OrganizationID: scope.ID, ProjectID: p, Uuid: customer, TokenHash: hash, ExpiresAt: expires,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			err = model.ErrCustomerNotFound
		}
		return row, err
	})
}

// send saves an invitation with a new link and mails it after the commit. A
// failed delivery is logged; the invitation stays and can be sent again.
func (s *Customers) send(ctx context.Context, scope orgctx.Scope, user int64, project uuid.UUID, save func(q *db.Queries, project int64, hash string, expires pgtype.Timestamptz) (db.WorkProjectCustomer, error)) (model.ProjectCustomer, error) {
	p, err := s.projects.load(ctx, scope.ID, user, project, authz.CanManage)
	if err != nil {
		return model.ProjectCustomer{}, err
	}
	// A customer stays for good, so a temporary manager may not add one (TMS-12).
	if err := s.projects.managesUntil(ctx, scope.ID, user, object(p.ID), time.Time{}); err != nil {
		return model.ProjectCustomer{}, err
	}
	if ok, _ := s.limiter.Allow(ctx, "work-portal-invite", strconv.FormatInt(scope.ID, 10), customerInviteLimit, customerInviteWindow); !ok {
		return model.ProjectCustomer{}, model.ErrInviteLimit
	}
	token, err := orgusecase.NewInvitationToken()
	if err != nil {
		return model.ProjectCustomer{}, err
	}
	expires := pgtype.Timestamptz{Time: time.Now().Add(customerInviteTTL), Valid: true}
	var row db.WorkProjectCustomer
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "customer_invited", p.Uuid, map[string]any{"customer_uuid": row.Uuid.String(), "role": row.Role})}
	}
	err = s.change(ctx, scope.ID, user, p.ID, entry, func(q *db.Queries) error {
		row, err = save(q, p.ID, portalHash(token), expires)
		return err
	})
	if err != nil {
		return model.ProjectCustomer{}, err
	}
	if err := s.mail(ctx, scope, user, p.Name, row, token); err != nil && s.log != nil {
		s.log.ErrorContext(ctx, "work_portal_invitation_not_sent", "customer_uuid", row.Uuid, "error", err)
	}
	return model.ProjectCustomer{
		UUID: row.Uuid, Email: row.Email, Role: row.Role, Status: invitationStatus(row.ExpiresAt),
		ExpiresAt: row.ExpiresAt.Time.UTC(), CreatedAt: row.CreatedAt.Time.UTC(),
	}, nil
}

func (s *Customers) mail(ctx context.Context, scope orgctx.Scope, user int64, project string, row db.WorkProjectCustomer, token string) error {
	inviter := scope.Name
	if u, err := s.projects.q.GetUserByID(ctx, user); err == nil {
		if name := strings.TrimSpace(u.Name + " " + u.Surname); name != "" {
			inviter = name
		}
	}
	lang := "tr"
	if c, err := s.projects.q.FindContactByEmail(ctx, db.FindContactByEmailParams{OrganizationID: scope.ID, Email: row.Email}); err == nil {
		lang = portalLanguage(c.Locale)
	}
	link := s.baseURL + "/portal/" + url.PathEscape(scope.Slug) + "/invite/" + token
	_, err := s.notifier.Enqueue(ctx, notifmodel.EnqueueInput{
		Channels: []string{notifmodel.ChannelEmail}, Recipient: &row.Email, Language: lang,
		TemplateCode: customerInviteEmail, SourceEvent: customerInviteEmail, ActionURL: &link, Priority: notifmodel.PriorityHigh,
		TemplateVars: map[string]string{
			"inviter": inviter, "organization": scope.Name, "project": project, "link": link,
			"expires_at": row.ExpiresAt.Time.In(time.FixedZone("TRT", 3*60*60)).Format("02.01.2006 15:04") + " (UTC+3)",
		},
	})
	return err
}

// Remove withdraws an invitation or ends the customer's access to the
// project. Their portal account stays.
func (s *Customers) Remove(ctx context.Context, org, user int64, project, customer uuid.UUID) error {
	p, err := s.projects.load(ctx, org, user, project, authz.CanManage)
	if err != nil {
		return err
	}
	entry := func() []audit.Entry {
		return []audit.Entry{projectAudit(user, "customer_removed", p.Uuid, map[string]any{"customer_uuid": customer.String()})}
	}
	return s.change(ctx, org, user, p.ID, entry, func(q *db.Queries) error {
		n, err := q.DeleteWorkProjectCustomer(ctx, db.DeleteWorkProjectCustomerParams{OrganizationID: org, ProjectID: p.ID, Uuid: customer})
		if err == nil && n == 0 {
			err = model.ErrCustomerNotFound
		}
		return err
	})
}

// change is Projects.change for the customers of a project.
func (s *Customers) change(ctx context.Context, org, user, project int64, entries func() []audit.Entry, fn func(q *db.Queries) error) error {
	return s.projects.change(ctx, org, user, project, entries, func(q *db.Queries, _ db.WorkProject) (string, []string, error) {
		if err := fn(q); err != nil {
			return "", nil, err
		}
		return events.WorkProjectUpdated, []string{"customers"}, q.TouchWorkProject(ctx, db.TouchWorkProjectParams{OrganizationID: org, ID: project})
	})
}

// Preview shows the invitation of a link. It changes nothing, so mail
// scanners that open links do not use it up.
func (s *Customers) Preview(ctx context.Context, scope orgctx.Scope, token string) (model.PortalInvitation, error) {
	inv, err := s.invitation(ctx, scope.ID, token)
	if err != nil {
		return model.PortalInvitation{}, err
	}
	out := model.PortalInvitation{
		Organization: model.PortalOrganization{Slug: scope.Slug, Name: scope.Name}, Project: inv.ProjectName,
		EmailMasked: orgusecase.MaskEmail(inv.Email), Status: invitationStatus(inv.ExpiresAt), ExpiresAt: inv.ExpiresAt.Time.UTC(),
	}
	if inv.AcceptedAt.Valid {
		out.Status = "accepted"
	}
	_, err = s.projects.q.WorkPortalAccountByEmail(ctx, db.WorkPortalAccountByEmailParams{OrganizationID: scope.ID, Email: inv.Email})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return model.PortalInvitation{}, err
	}
	out.HasAccount = err == nil
	return out, nil
}

// Accept gives the invited address the project, opening its portal account
// (and contact) when it has none.
func (s *Customers) Accept(ctx context.Context, scope orgctx.Scope, token string, in model.AcceptInvitationInput) (model.AcceptedInvitation, error) {
	org := scope.ID
	found, err := s.invitation(ctx, org, token)
	if err != nil {
		return model.AcceptedInvitation{}, err
	}
	var out model.AcceptedInvitation
	var customer audit.Actor
	entries := func() []audit.Entry {
		joined := projectAudit(0, "customer_joined", found.ProjectUuid, map[string]any{"customer_uuid": out.Customer.String()})
		joined.Actor = customer
		if out.Account == nil {
			return []audit.Entry{joined}
		}
		return []audit.Entry{joined, portalAudit(customer, "created", *out.Account, map[string]any{"role": model.PortalRoleOwn})}
	}
	err = s.change(ctx, org, 0, found.ProjectID, entries, func(q *db.Queries) error {
		inv, err := q.LockWorkPortalInvitation(ctx, db.LockWorkPortalInvitationParams{OrganizationID: org, TokenHash: portalHash(token)})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return model.ErrInvitationNotFound
		case err != nil:
			return err
		case inv.AcceptedAt.Valid:
			return model.ErrInvitationUsed
		case invitationStatus(inv.ExpiresAt) == model.CustomerExpired:
			return model.ErrInvitationExpired
		}
		out.Customer = inv.Uuid
		account, err := q.WorkPortalAccountByEmail(ctx, db.WorkPortalAccountByEmailParams{OrganizationID: org, Email: inv.Email})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			opened, err := s.openAccount(ctx, q, org, inv, in.Name)
			if err != nil {
				return err
			}
			account.ID, out.Account = opened.ID, &opened.Uuid
		case err != nil:
			return err
		case account.Status != model.PortalActive || account.Blocked:
			return model.ErrPortalAccountClosed
		}
		customer = audit.Customer(account.ID)
		return q.AcceptWorkPortalInvitation(ctx, db.AcceptWorkPortalInvitationParams{
			OrganizationID: org, ID: inv.ID, AccountID: pgtype.Int8{Int64: account.ID, Valid: true},
		})
	})
	if errors.Is(err, model.ErrArchived) {
		err = model.ErrInvitationNotFound
	}
	if err != nil {
		return model.AcceptedInvitation{}, err
	}
	p, err := s.projects.q.GetWorkProjectView(ctx, db.GetWorkProjectViewParams{OrganizationID: org, ID: found.ProjectID})
	out.Project = p.Uuid
	return out, err
}

func (s *Customers) invitation(ctx context.Context, org int64, token string) (db.GetWorkPortalInvitationRow, error) {
	row, err := s.projects.q.GetWorkPortalInvitation(ctx, db.GetWorkPortalInvitationParams{OrganizationID: org, TokenHash: portalHash(token)})
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrInvitationNotFound
	}
	return row, err
}

// openAccount opens the account of the invited address. The role stays 'own':
// the invitation's role is for its project, not for the whole organization.
func (s *Customers) openAccount(ctx context.Context, q *db.Queries, org int64, inv db.WorkProjectCustomer, rawName string) (db.WorkPortalAccount, error) {
	name := strings.TrimSpace(rawName)
	if n := utf8.RuneCountInString(name); n == 0 || n > maxCustomerName {
		return db.WorkPortalAccount{}, invalid("name", "invalid", fmt.Sprintf("1-%d characters", maxCustomerName))
	}
	blocked, err := q.WorkPortalContactBlocked(ctx, db.WorkPortalContactBlockedParams{OrganizationID: org, Email: inv.Email})
	if err != nil {
		return db.WorkPortalAccount{}, err
	}
	if blocked {
		return db.WorkPortalAccount{}, model.ErrPortalAccountClosed
	}
	contact, err := q.WorkPortalContactByEmail(ctx, db.WorkPortalContactByEmailParams{OrganizationID: org, Email: inv.Email})
	if errors.Is(err, pgx.ErrNoRows) {
		contact, err = newContact(ctx, q, org, name, inv.Email)
	}
	if err != nil {
		return db.WorkPortalAccount{}, err
	}
	row, err := q.CreateWorkPortalAccount(ctx, db.CreateWorkPortalAccountParams{
		OrganizationID: org, ContactID: contact, Email: inv.Email, Role: model.PortalRoleOwn, CreatedBy: inv.InvitedBy,
	})
	if err != nil {
		return row, portalConflict(err)
	}
	return row, portalEvent(ctx, q, events.WorkPortalAccountCreated, org, 0, row.ID, row.Uuid, nil)
}

// newContact adds a contact as the directory does: the domain of the address
// picks the company, and contact.created is written.
func newContact(ctx context.Context, q *db.Queries, org int64, name, email string) (int64, error) {
	company := pgtype.Int8{}
	if domain := convrepository.CompanyDomain(email); domain != "" {
		co, err := q.GetCompanyByDomain(ctx, db.GetCompanyByDomainParams{OrganizationID: org, Domain: domain})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		company = pgtype.Int8{Int64: co.ID, Valid: err == nil}
	}
	c, err := q.InsertContact(ctx, db.InsertContactParams{
		OrganizationID: org, CompanyID: company, Name: name, Email: pgtype.Text{String: email, Valid: true}, CustomFields: []byte("{}"),
	})
	if err != nil {
		return 0, err
	}
	return c.ID, outbox.EnqueueQueries(ctx, q, events.New(events.ContactCreated).WithOrganization(org).WithEntity("contact", &c.ID, &c.Uuid).
		WithPayload(map[string]any{"contact_uuid": c.Uuid, "contact_external_id": nil}).WithIdempotencyKey(c.Uuid.String()))
}

func invitationStatus(expires pgtype.Timestamptz) string {
	if time.Now().Before(expires.Time) {
		return model.CustomerPending
	}
	return model.CustomerExpired
}
