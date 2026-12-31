package usecase

import "testing"

func TestValidPhone(t *testing.T) {
	for _, p := range []string{"+90 555 000 00 32", "0 (555) 111-22-33", "05551112233", "444.0.123"} {
		if !validPhone(p) {
			t.Errorf("%q rejected", p)
		}
	}
	for _, p := range []string{"abc", "555 abc 11 22", "12", "++--()", "123456789012345678901"} {
		if validPhone(p) {
			t.Errorf("%q accepted", p)
		}
	}
}
