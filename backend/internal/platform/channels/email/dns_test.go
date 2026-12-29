package email

import (
	"context"
	"errors"
	"net"
	"testing"
)

func TestDMARCOfSubdomain(t *testing.T) {
	records := map[string]string{
		"_dmarc.acme.com.tr":       "v=DMARC1; p=reject;",
		"_dmarc.destek.own.com":    "v=DMARC1; p=none;",
		"_dmarc.own.com":           "v=DMARC1; p=quarantine;",
		"_dmarc.com.tr":            "v=DMARC1; p=reject;",
		"_dmarc.destek.other.test": "something else",
	}
	lookup := func(_ context.Context, name string) ([]string, error) {
		if v, ok := records[name]; ok {
			return []string{v}, nil
		}
		return nil, &net.DNSError{IsNotFound: true}
	}
	for domain, want := range map[string]string{
		"acme.com.tr": "v=DMARC1; p=reject;", "destek.acme.com.tr": "v=DMARC1; p=reject;",
		"destek.own.com": "v=DMARC1; p=none;", "destek.other.test": "", "yok.com.tr": "",
	} {
		if got, err := lookupDMARC(context.Background(), lookup, domain); err != nil || got != want {
			t.Errorf("policy of %s = %q %v, want %q", domain, got, err, want)
		}
	}
	down := errors.New("dns is down")
	if _, err := lookupDMARC(context.Background(), func(context.Context, string) ([]string, error) { return nil, down }, "acme.com"); !errors.Is(err, down) {
		t.Errorf("err = %v", err)
	}
	for domain, want := range map[string]string{
		"acme.com": "_dmarc", "acme.com.tr": "_dmarc", "destek.acme.com.tr": "_dmarc.destek", "a.b.acme.com": "_dmarc.a.b",
	} {
		if got := DMARCName(domain); got != want {
			t.Errorf("name for %s = %q, want %q", domain, got, want)
		}
	}
}
