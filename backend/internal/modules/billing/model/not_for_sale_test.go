package model

import (
	"errors"
	"testing"
)

// CF-175 (WhatsApp Model A): WhatsApp features may limit a package but are
// never priced, so no invoice carries a WhatsApp usage line.
func TestWhatsAppFeaturesAreNotPriced(t *testing.T) {
	features := map[string]string{"whatsapp.templates": "limit", "channels.whatsapp": "limit", "ai.resolutions": "limit"}
	version := func(tier string) VersionInput {
		limit := int64(100)
		v := VersionInput{
			Entitlements: []Grant{{Feature: "whatsapp.templates", Limit: &limit}, {Feature: "channels.whatsapp", Limit: &limit}, {Feature: "ai.resolutions", Limit: &limit}},
			Prices:       []Price{{Interval: "monthly", Currency: "TRY", Amount: 1000}},
		}
		if tier != "" {
			v.Prices[0].Tiers = []Tier{{Feature: tier, Lower: 0, UnitAmount: 50}}
		}
		return v
	}
	for _, tier := range []string{"", "ai.resolutions"} {
		v := version(tier)
		if err := v.Validate(features); err != nil {
			t.Fatalf("tier %q: %v", tier, err)
		}
	}
	for _, tier := range []string{"whatsapp.templates", "channels.whatsapp"} {
		v := version(tier)
		if err := v.Validate(features); !errors.Is(err, ErrInvalid) {
			t.Fatalf("tier %q accepted: %v", tier, err)
		}
	}
	for key, want := range map[string]bool{"whatsapp.templates": true, "channels.whatsapp": true, "channels": false, "ai.resolutions": false, "sms": false} {
		if NotForSale(key) != want {
			t.Fatalf("NotForSale(%q) != %v", key, want)
		}
	}
}
