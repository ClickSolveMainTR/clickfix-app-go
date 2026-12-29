package email

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/emersion/go-msgauth/dkim"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
)

func TestSenderCheck(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	a := New(Config{InboundDomain: domain})
	a.lookupTXT = func(_ context.Context, name string) ([]string, error) {
		if strings.HasPrefix(name, "down.") {
			return nil, errors.New("dns is down")
		}
		return []string{"v=DKIM1; k=ed25519; p=" + base64.StdEncoding.EncodeToString(pub)}, nil
	}
	mail := func(headers ...string) string {
		return strings.Join(append(headers, "To: destek@firma.test", "Subject: Fatura", "Message-ID: <1@x>", "", "Merhaba", ""), "\r\n")
	}
	sign := func(domain, selector, raw string) string {
		t.Helper()
		var out bytes.Buffer
		if err := dkim.Sign(&out, strings.NewReader(raw), &dkim.SignOptions{Domain: domain, Selector: selector, Signer: key,
			HeaderCanonicalization: dkim.CanonicalizationRelaxed, BodyCanonicalization: dkim.CanonicalizationRelaxed}); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	const from = "From: Ali <ali@acme.com.tr>"
	ses := func(spf, envelope string) string {
		return "Authentication-Results: amazonses.com; spf=" + spf + " (spfCheck: domain of x designates 192.0.2.1 as permitted sender) client-ip=192.0.2.1; envelope-from=" + envelope + "; helo=mx.test; dmarc=none header.from=acme.com.tr;"
	}
	const google = "Authentication-Results: mx.google.com;\r\n       spf=pass (google.com: domain of ali@acme.com.tr designates 192.0.2.1 as permitted sender) smtp.mailfrom=ali@acme.com.tr"
	imap := func(host string) channels.Instance {
		inst := instance()
		inst.Credentials = channels.Credentials{FieldProvider: ProviderIMAP, FieldIMAPHost: host}
		return inst
	}
	signed := sign("acme.com.tr", "s", mail(from))

	for _, tc := range []struct {
		name string
		inst channels.Instance
		raw  string
		want SenderCheck
	}{
		{"signed", instance(), signed, SenderCheck{Status: SenderVerified, Method: "dkim"}},
		{"signed, bare newlines", instance(), strings.ReplaceAll(signed, "\r\n", "\n"), SenderCheck{Status: SenderVerified, Method: "dkim"}},
		{"signed by a subdomain", instance(), sign("mail.acme.com.tr", "s", mail(from)), SenderCheck{Status: SenderVerified, Method: "dkim"}},
		{"a second, foreign signature", instance(), sign("evil.test", "s", signed), SenderCheck{Status: SenderVerified, Method: "dkim"}},
		{"spf at SES", instance(), mail(ses("pass", "ali@acme.com.tr"), from), SenderCheck{Status: SenderVerified, Method: "spf"}},
		{"spf at Gmail", imap("imap.gmail.com"), mail(google, from), SenderCheck{Status: SenderVerified, Method: "spf"}},

		{"nothing", instance(), mail(from), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"signed by somebody else", instance(), sign("evil.test", "s", mail(from)), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"signed by a public suffix", instance(), sign("com.tr", "s", mail(from)), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"changed after signing", instance(), strings.Replace(signed, "Merhaba", "IBAN", 1), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"dns is down", instance(), sign("acme.com.tr", "down", mail(from)), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"a From on top of the signed one", instance(), "From: Can <can@acme.com.tr>\r\n" + signed, SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"two addresses", instance(), sign("acme.com.tr", "s", mail("From: ali@acme.com.tr, can@evil.test")), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"reply-to of a customer", instance(), sign("evil.test", "s", mail("From: x@evil.test", "Reply-To: ali@acme.com.tr")), SenderCheck{Status: SenderUnverified, Reason: ReasonReplyTo}},
		{"reply-to of a colleague", instance(), sign("acme.com.tr", "s", mail(from, "Reply-To: can@acme.com.tr")), SenderCheck{Status: SenderUnverified, Reason: ReasonReplyTo}},
		{"spf fails", instance(), mail(ses("fail", "ali@acme.com.tr"), from), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"spf of a forwarder", instance(), mail(ses("pass", "destek+caf_=ali@acme.com.tr"), from), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"spf with a forged envelope", instance(), mail(ses("pass", "a;envelope-from=ali@acme.com.tr;x@evil.test"), from), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"spf with a quoted envelope", instance(), mail(ses("pass", `"ali@acme.com.tr"`), from), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"spf written by the sender", instance(), mail(ses("fail", "x@evil.test"), ses("pass", "ali@acme.com.tr"), from), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"spf of another receiver", instance(), mail(google, from), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
		{"spf at an unknown server", imap("mail.firma.test"), mail(google, from), SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := a.ParseRaw(context.Background(), []byte(tc.raw), tc.inst, "x")
			if err != nil || len(res.Messages) != 1 {
				t.Fatalf("mail lost: %+v %v", res, err)
			}
			m := res.Messages[0]
			if got := m.Attributes[AttrSenderCheck]; got != tc.want {
				t.Errorf("check = %+v, want %+v", got, tc.want)
			}
			if m.From.Verified != (tc.want.Status == SenderVerified) {
				t.Errorf("sender verified = %v", m.From.Verified)
			}
		})
	}
}
