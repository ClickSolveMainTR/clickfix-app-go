package email

import (
	"bytes"
	"context"
	"net"
	"net/mail"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/emersion/go-msgauth/dkim"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// AttrSenderCheck is the message attribute that holds the SenderCheck.
const AttrSenderCheck = "sender_check"

// Results of a sender check.
const (
	SenderVerified   = "verified"
	SenderUnverified = "unverified"
	// ReasonUnproven: neither DKIM nor SPF ties the mail to its From address.
	ReasonUnproven = "unproven"
	// ReasonReplyTo: the mail counts as sent by its Reply-To address, which is
	// not the address it came from. Anybody may write any Reply-To.
	ReasonReplyTo = "reply_to"
)

// SenderCheck says whether a mail really comes from the address it is filed
// under (TMS-49). From is free text: anybody can write a customer's address.
type SenderCheck struct {
	Status string `json:"status"`
	// Method is dkim or spf when verified.
	Method string `json:"method,omitempty"`
	Reason string `json:"reason,omitempty"`
}

const (
	senderCheckTimeout = 10 * time.Second
	maxDKIMSignatures  = 5
)

// checkSender proves the sender with a DKIM signature of the From domain, or
// with an SPF result for exactly the From address. A DNS failure leaves the
// sender unverified: retrying would let one mail hold up a mailbox.
func (a *Adapter) checkSender(ctx context.Context, raw []byte, p *Parsed, sender Address, inst channels.Instance) SenderCheck {
	from, ok := soleFrom(raw, p.Header)
	if !ok {
		return SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}
	}
	if !strings.EqualFold(sender.Address, from) {
		return SenderCheck{Status: SenderUnverified, Reason: ReasonReplyTo}
	}
	if spfPassed(p.Header, trustedReceiver(inst), from) {
		return SenderCheck{Status: SenderVerified, Method: "spf"}
	}
	if a.dkimPassed(ctx, raw, domainOf(from)) {
		return SenderCheck{Status: SenderVerified, Method: "dkim"}
	}
	return SenderCheck{Status: SenderUnverified, Reason: ReasonUnproven}
}

// soleFrom returns the address of the From header. With two of them the one
// that is shown need not be the one that is signed, so that is refused. The raw
// header is counted because parsers differ on odd spellings such as "From :".
func soleFrom(raw []byte, h textproto.MIMEHeader) (string, bool) {
	n := 0
	for line := range bytes.Lines(raw) {
		if len(bytes.TrimRight(line, "\r\n")) == 0 {
			break
		}
		if key, _, ok := bytes.Cut(line, []byte(":")); ok && line[0] != ' ' && line[0] != '\t' && bytes.EqualFold(bytes.TrimSpace(key), []byte("from")) {
			n++
		}
	}
	if n != 1 {
		return "", false
	}
	parser := mail.AddressParser{WordDecoder: wordDecoder}
	list, err := parser.ParseList(h.Get("From"))
	if err != nil || len(list) != 1 {
		return "", false
	}
	return strings.ToLower(list[0].Address), true
}

func (a *Adapter) dkimPassed(ctx context.Context, raw []byte, domain string) bool {
	ctx, cancel := context.WithTimeout(ctx, senderCheckTimeout)
	defer cancel()
	if !bytes.Contains(raw, []byte("\r\n")) {
		raw = bytes.ReplaceAll(raw, []byte("\n"), []byte("\r\n")) // signed as sent
	}
	// The error is about the message as a whole or about signatures beyond the
	// limit; each result carries its own.
	results, _ := dkim.VerifyWithOptions(bytes.NewReader(raw), &dkim.VerifyOptions{
		LookupTXT:        func(name string) ([]string, error) { return a.lookupTXT(ctx, name) },
		MaxVerifications: maxDKIMSignatures,
	})
	return slices.ContainsFunc(results, func(v *dkim.Verification) bool {
		return v.Err == nil && sameOrganization(v.Domain, domain)
	})
}

// sameOrganization is the relaxed alignment of DMARC: mail.acme.com signs for
// acme.com, but nobody signs for a public suffix such as com.tr.
func sameOrganization(a, b string) bool {
	x, y := organizationDomain(a), organizationDomain(b)
	return x != "" && x == y
}

func organizationDomain(d string) string {
	d, err := idna.Lookup.ToASCII(strings.TrimSuffix(d, "."))
	if err != nil {
		return ""
	}
	d, err = publicsuffix.EffectiveTLDPlusOne(d)
	if err != nil {
		return ""
	}
	return d
}

// trustedReceiver names the server whose Authentication-Results can be
// believed: one that always puts its own on top of what the sender wrote. We
// never see the sender's IP, so SPF is only known from there. Any other IMAP
// server has none and its mail needs DKIM.
func trustedReceiver(inst channels.Instance) string {
	if provider(inst.Credentials) != ProviderIMAP {
		return "amazonses.com" // Resend receives through SES
	}
	switch strings.ToLower(strings.TrimSpace(inst.Credentials[FieldIMAPHost])) {
	case "imap.gmail.com", "imap.googlemail.com":
		return "mx.google.com"
	}
	return ""
}

var (
	spfResultRE = regexp.MustCompile(`(?i)\bspf\s*=\s*([a-z]+)`)
	envelopeRE  = regexp.MustCompile(`(?i)\b(?:smtp\.mailfrom|envelope-from)\s*=\s*([^\s;()]+)`)
)

// spfPassed reads the topmost Authentication-Results. The envelope address must
// be the From address itself, not only share its domain: a mailbox that forwards
// to us passes SPF with its own envelope, whatever From says. The envelope is
// the sender's text, so a header where a value is quoted or stands twice is not
// believed.
func spfPassed(h textproto.MIMEHeader, receiver, from string) bool {
	results := h["Authentication-Results"]
	if receiver == "" || len(results) == 0 {
		return false
	}
	id, rest, _ := strings.Cut(results[0], ";")
	if !strings.EqualFold(strings.TrimSpace(id), receiver) || strings.ContainsAny(rest, `"\`) {
		return false
	}
	spf, envelope := spfResultRE.FindAllStringSubmatch(rest, -1), envelopeRE.FindAllStringSubmatch(rest, -1)
	return len(spf) == 1 && strings.EqualFold(spf[0][1], "pass") && len(envelope) == 1 && strings.EqualFold(envelope[0][1], from)
}

func lookupTXT(ctx context.Context, name string) ([]string, error) {
	return net.DefaultResolver.LookupTXT(ctx, name)
}
