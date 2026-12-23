package usecase

import (
	"context"
	"errors"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// emailDomain returns the normalized domain of an address, "" when malformed.
func emailDomain(email string) string {
	at := strings.LastIndex(email, "@")
	if at < 1 {
		return ""
	}
	d, e := NormalizeDomain(email[at+1:])
	if e != nil {
		return ""
	}
	return d
}

// Discover returns the organization that signs in the address's domain. The
// answer depends on the domain only, so it never tells whether an account
// exists.
func (s *Service) Discover(ctx context.Context, email string) (uuid.UUID, error) {
	domain := emailDomain(strings.TrimSpace(email))
	if domain == "" {
		return uuid.Nil, ErrInvalid
	}
	o, e := s.Repo.Q.SSODiscover(ctx, domain)
	if e != nil {
		return uuid.Nil, e
	}
	if e = entitlement.Require(ctx, s.Entitlements, o.ID, "security.sso"); e != nil {
		return uuid.Nil, pgx.ErrNoRows
	}
	return o.Uuid, nil
}

// member resolves the IdP subject to an active member. An unknown subject is
// linked once, when the IdP vouches for an address in a verified domain that
// belongs to an existing member; nobody becomes a member here.
func (s *Service) member(ctx context.Context, org int64, id identity) (db.SSOUserRow, error) {
	key := db.SSOUserParams{OrganizationID: org, ExternalID: id.Subject}
	user, e := s.Repo.Q.SSOUser(ctx, key)
	domain := emailDomain(id.Email)
	if !errors.Is(e, pgx.ErrNoRows) || domain == "" {
		return user, e
	}
	var linked db.SSOLinkMemberRow
	e = s.Repo.Transaction(ctx, func(q *db.Queries) error {
		var e error
		if linked, e = q.SSOLinkMember(ctx, db.SSOLinkMemberParams{OrganizationID: org, Email: id.Email, Domain: domain, ExternalID: id.Subject}); e != nil {
			return e
		}
		return outbox.EnqueueQueries(ctx, q, events.New(events.SecuritySSOIdentityLinked).WithOrganization(org).WithActor(linked.UserID).WithEntity("sso_identity", &linked.ID, &linked.Uuid).WithPayload(map[string]any{"identity_uuid": linked.Uuid}))
	})
	switch {
	case e == nil:
		s.Activity.Record(orgctx.WithOrganizationID(ctx, org), &linked.UserID, events.SecuritySSOIdentityLinked, "sso", nil, map[string]any{"identity_uuid": linked.Uuid}, nil)
	case !errors.Is(e, pgx.ErrNoRows):
		return db.SSOUserRow{}, e
	}
	// No row is also what the slower of two parallel first sign-ins sees.
	return s.Repo.Q.SSOUser(ctx, key)
}

// directSignIn decides whether the BFF may open a panel session. Owning the
// account's e-mail domain is what justifies it, and the provider must vouch
// for that very address (vouched): links can also come from SCIM, so the
// identity link alone is not enough. SAML vouches for no address.
func (s *Service) directSignIn(ctx context.Context, org int64, user db.SSOUserRow, vouched string) (bool, error) {
	domain := emailDomain(user.Email)
	if domain == "" || !strings.EqualFold(vouched, user.Email) {
		return false, nil
	}
	return s.Repo.Q.SSODirectSignIn(ctx, db.SSODirectSignInParams{OrganizationID: org, Domain: domain, UserID: user.ID})
}
