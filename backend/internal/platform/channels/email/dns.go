package email

import (
	"context"
	"errors"
	"net"
	"strings"
)

// RecommendedDMARC is the record the domain wizard suggests when a domain
// has none (monitoring only, so nothing is rejected while it is set up).
const RecommendedDMARC = "v=DMARC1; p=none;"

// LookupDMARC returns the DMARC policy that applies to a domain ("" when there
// is none): its own, else the one of the organization's domain. Without the
// latter the wizard would ask a subdomain for a record it does not need.
// Resend verifies SPF and DKIM; DMARC is checked here for the wizard.
func LookupDMARC(ctx context.Context, domain string) (string, error) {
	return lookupDMARC(ctx, lookupTXT, domain)
}

func lookupDMARC(ctx context.Context, lookup func(context.Context, string) ([]string, error), domain string) (string, error) {
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	names := []string{domain}
	if org := organizationDomain(domain); org != "" && org != domain {
		names = append(names, org)
	}
	for _, name := range names {
		txts, err := lookup(ctx, "_dmarc."+name)
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			continue
		}
		if err != nil {
			return "", err
		}
		for _, t := range txts {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), "v=dmarc1") {
				return strings.TrimSpace(t), nil
			}
		}
	}
	return "", nil
}

// DMARCName is the record name of a domain's DMARC policy, relative to the
// organization's domain like the names Resend gives: _dmarc.destek for
// destek.acme.com. A bare _dmarc there would replace the policy of the company.
func DMARCName(domain string) string {
	domain = strings.ToLower(strings.TrimSuffix(domain, "."))
	if sub, ok := strings.CutSuffix(domain, "."+organizationDomain(domain)); ok {
		return "_dmarc." + sub
	}
	return "_dmarc"
}
