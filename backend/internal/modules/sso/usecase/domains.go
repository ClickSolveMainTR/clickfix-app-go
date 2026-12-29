package usecase

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"golang.org/x/net/idna"
)

const (
	maxDomains      = 20
	txtHostPrefix   = "_clickfix-sso."
	txtValuePrefix  = "clickfix-sso-verification="
	txtLookupBudget = 5 * time.Second
)

// Domain is an e-mail domain claimed by an organization. It matches accounts
// only once VerifiedAt is set (the TXT record was found).
type Domain struct {
	UUID       uuid.UUID  `json:"uuid"`
	Domain     string     `json:"domain"`
	TXTName    string     `json:"txt_name"`
	TXTValue   string     `json:"txt_value"`
	VerifiedAt *time.Time `json:"verified_at"`
}

func domainView(d db.OrganizationSsoDomain) Domain {
	v := Domain{UUID: d.Uuid, Domain: d.Domain, TXTName: txtHostPrefix + d.Domain, TXTValue: txtValuePrefix + d.VerificationToken}
	if d.VerifiedAt.Valid {
		v.VerifiedAt = &d.VerifiedAt.Time
	}
	return v
}

// NormalizeDomain returns the lower-case ASCII (punycode) form of a domain.
func NormalizeDomain(raw string) (string, error) {
	d, e := idna.Lookup.ToASCII(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if e != nil || len(d) > 253 || !strings.Contains(d, ".") {
		return "", ErrInvalid
	}
	for _, label := range strings.Split(d, ".") {
		if label == "" || len(label) > 63 {
			return "", ErrInvalid
		}
	}
	if _, e := netip.ParseAddr(d); e == nil {
		return "", ErrInvalid
	}
	return d, nil
}

func (s *Service) Domains(ctx context.Context, org int64) ([]Domain, error) {
	rows, e := s.Repo.Q.SSODomains(ctx, org)
	if e != nil {
		return nil, e
	}
	out := make([]Domain, 0, len(rows))
	for _, d := range rows {
		out = append(out, domainView(d))
	}
	return out, nil
}

func (s *Service) AddDomain(ctx context.Context, org int64, raw string) (Domain, error) {
	if e := entitlement.Require(ctx, s.Entitlements, org, "security.sso"); e != nil {
		return Domain{}, e
	}
	name, e := NormalizeDomain(raw)
	if e != nil {
		return Domain{}, e
	}
	rows, e := s.Repo.Q.SSODomains(ctx, org)
	if e != nil {
		return Domain{}, e
	}
	if len(rows) >= maxDomains {
		return Domain{}, ErrInvalid
	}
	token, e := Random()
	if e != nil {
		return Domain{}, e
	}
	return s.changeDomain(ctx, org, events.SecuritySSODomainAdded, func(q *db.Queries) (db.OrganizationSsoDomain, error) {
		return q.SSODomainCreate(ctx, db.SSODomainCreateParams{OrganizationID: org, Domain: name, VerificationToken: token})
	})
}

// VerifyDomain looks the TXT record up. Without a match the domain is returned
// still unverified; a domain verified by another organization is a unique
// violation (409).
func (s *Service) VerifyDomain(ctx context.Context, org int64, id uuid.UUID) (Domain, error) {
	if e := entitlement.Require(ctx, s.Entitlements, org, "security.sso"); e != nil {
		return Domain{}, e
	}
	d, e := s.Repo.Q.SSODomain(ctx, db.SSODomainParams{OrganizationID: org, Uuid: id})
	if e != nil {
		return Domain{}, e
	}
	view := domainView(d)
	if view.VerifiedAt != nil || !s.hasTXT(ctx, view.TXTName, view.TXTValue) {
		return view, nil
	}
	return s.changeDomain(ctx, org, events.SecuritySSODomainVerified, func(q *db.Queries) (db.OrganizationSsoDomain, error) {
		return q.SSODomainVerify(ctx, db.SSODomainVerifyParams{OrganizationID: org, Uuid: id})
	})
}

func (s *Service) RemoveDomain(ctx context.Context, org int64, id uuid.UUID) error {
	_, e := s.changeDomain(ctx, org, events.SecuritySSODomainRemoved, func(q *db.Queries) (db.OrganizationSsoDomain, error) {
		return q.SSODomainDelete(ctx, db.SSODomainDeleteParams{OrganizationID: org, Uuid: id})
	})
	return e
}

// changeDomain writes the row and its outbox event in one transaction, then
// the audit record.
func (s *Service) changeDomain(ctx context.Context, org int64, event string, fn func(*db.Queries) (db.OrganizationSsoDomain, error)) (Domain, error) {
	var row db.OrganizationSsoDomain
	e := s.Repo.Transaction(ctx, func(q *db.Queries) error {
		var e error
		if row, e = fn(q); e != nil {
			return e
		}
		return outbox.EnqueueQueries(ctx, q, events.New(event).WithOrganization(org).WithEntity("sso_domain", &row.ID, &row.Uuid).WithPayload(map[string]any{"domain_uuid": row.Uuid}))
	})
	if e != nil {
		return Domain{}, e
	}
	s.Activity.Record(orgctx.WithOrganizationID(ctx, org), nil, event, "sso", nil, map[string]any{"domain": row.Domain}, nil)
	return domainView(row), nil
}

// hasTXT treats a failed lookup like a missing record: the caller can retry.
func (s *Service) hasTXT(ctx context.Context, name, value string) bool {
	lookup := s.LookupTXT
	if lookup == nil {
		lookup = net.DefaultResolver.LookupTXT
	}
	ctx, cancel := context.WithTimeout(ctx, txtLookupBudget)
	defer cancel()
	records, e := lookup(ctx, name)
	if e != nil {
		return false
	}
	for _, r := range records {
		if strings.TrimSpace(r) == value {
			return true
		}
	}
	return false
}
