package model

import "testing"

func TestReplyWaitSeconds(t *testing.T) {
	for stored, want := range map[int32]int32{0: 60, -5: 60, 9: 60, 10: 10, 90: 90, 600: 600, 601: 60} {
		cfg := DefaultConfig()
		cfg.ReplyWaitLimit = stored
		if got := cfg.ReplyWaitSeconds(); got != want {
			t.Errorf("limit %d: %d, want %d", stored, got, want)
		}
		if err := cfg.Validate(); err != nil {
			t.Errorf("limit %d must fall back to the default, not fail: %v", stored, err)
		}
	}
}

func TestInactiveReason(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Channels = []string{"whatsapp"}
	cases := []struct {
		name, channel string
		hoursOnly     bool
		open          bool
		want          string
	}{
		{"enabled channel, around the clock", "whatsapp", false, false, ""},
		{"enabled channel, open", "whatsapp", true, true, ""},
		{"enabled channel, closed", "whatsapp", true, false, ReasonOutsideBusinessHours},
		{"channel not in scope", "email", false, true, ReasonChannelNotEnabled},
		{"channel not in scope wins over hours", "email", true, false, ReasonChannelNotEnabled},
	}
	for _, tc := range cases {
		c := cfg
		c.BusinessHoursOnly = tc.hoursOnly
		if got := c.InactiveReason(tc.channel, tc.open); got != tc.want {
			t.Errorf("%s: InactiveReason = %q, want %q", tc.name, got, tc.want)
		}
		if got := c.Active(tc.channel, tc.open); got != (tc.want == "") {
			t.Errorf("%s: Active = %v", tc.name, got)
		}
	}
}
