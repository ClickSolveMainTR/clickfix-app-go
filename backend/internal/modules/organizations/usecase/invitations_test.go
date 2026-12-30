package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	orgmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/organizations/model"
)

func TestInvitationTokenAndHash(t *testing.T) {
	a, err := NewInvitationToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewInvitationToken()
	if len(a) != 43 || a == b {
		t.Fatalf("tokens %q %q: want 32 random bytes in base64url", a, b)
	}
	sum := sha256.Sum256([]byte(a))
	if got := HashInvitationToken(a); got != hex.EncodeToString(sum[:]) || len(got) != 64 {
		t.Fatalf("hash = %q", got)
	}
	if HashInvitationToken(" "+a+"\n") != HashInvitationToken(a) {
		t.Fatal("hash must ignore surrounding whitespace from copied links")
	}
}

func TestMaskEmail(t *testing.T) {
	cases := map[string]string{
		"ayse.kaya@example.com": "a********@e******.com",
		"a@b.co":                "*@*.co",
		"ömer@şirket.com.tr":    "ö***@ş*********.tr",
		"broken":                "***",
	}
	for in, want := range cases {
		if got := MaskEmail(in); got != want {
			t.Errorf("MaskEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeEmail(t *testing.T) {
	if v, ok := normalizeEmail("  Ayse@Example.COM "); !ok || v != "ayse@example.com" {
		t.Fatalf("normalize = %q %v", v, ok)
	}
	for _, bad := range []string{"", "no-at", "Ayşe <a@b.co>", "a@b.co, c@d.co"} {
		if _, ok := normalizeEmail(bad); ok {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

// A password outside the policy is a field error of the form, not a server error.
func TestRegisterAndAcceptRejectsWeakPassword(t *testing.T) {
	m := &Management{accounts: stubAccounts{}}
	for pw, code := range map[string]string{
		"Dene1":     "too_short",
		"deneme123": "weak",
		"DENEME123": "weak",
		"DenemeAbc": "weak",
	} {
		_, err := m.RegisterAndAccept(context.Background(), "token", orgmodel.RegisterInvitedInput{Name: "Ayşe", Surname: "Yılmaz", Password: pw})
		var ve *ValidationError
		if !errors.As(err, &ve) || len(ve.Details) != 1 || ve.Details[0].Field != "password" || ve.Details[0].Code != code {
			t.Errorf("%q: err = %v, want password/%s", pw, err, code)
		}
	}
}

func TestInvitationRoleName(t *testing.T) {
	agent := orgmodel.TenantRoleRef{Key: "agent", Name: "Agent", IsTemplate: true}
	custom := orgmodel.TenantRoleRef{Key: "agent", Name: "Night Agent"}
	unknown := orgmodel.TenantRoleRef{Key: "new_template", Name: "New Template", IsTemplate: true}
	for _, c := range []struct {
		role orgmodel.TenantRoleRef
		lang string
		want string
	}{
		{agent, "tr", "Temsilci"},
		{agent, "en", "Agent"},
		{custom, "tr", "Night Agent"},
		{unknown, "tr", "New Template"},
	} {
		if got := invitationRoleName(c.role, c.lang); got != c.want {
			t.Errorf("invitationRoleName(%q, %q) = %q, want %q", c.role.Name, c.lang, got, c.want)
		}
	}
}
