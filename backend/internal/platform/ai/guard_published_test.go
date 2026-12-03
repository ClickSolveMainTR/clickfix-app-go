package ai

import (
	"strings"
	"testing"
)

// CF-258: the support number of a public article reaches the customer even
// when the organization does not unmask; the customer's own data does not.
func TestRenderGivesPublishedContactDetailsBack(t *testing.T) {
	m := NewMasker()
	customer := m.Mask("Numaram 0532 111 22 33, e-postam alice@example.com")
	article := m.MaskPublished("Destek: 0216 606 6282, destek@example.com. Sorumlu: Ayşe Hanım, TCKN 12345678901")
	if strings.Contains(article, "0216") || strings.Contains(article, "destek@") {
		t.Fatalf("the provider must still read masked text: %q", article)
	}
	got := m.Render(article+"\n"+customer, false)
	for _, want := range []string{"0216 606 6282", "destek@example.com"} {
		if !strings.Contains(got, want) {
			t.Errorf("published %q is missing in %q", want, got)
		}
	}
	for _, leaked := range []string{"0532", "alice@", "Ayşe", "12345678901"} {
		if strings.Contains(got, leaked) {
			t.Errorf("%q leaked in %q", leaked, got)
		}
	}
	// The model may write the number itself, in another format.
	if got := m.Render("Arayın: +90 216 606 62 82 ya da 0533 999 88 77", false); !strings.Contains(got, "+90 216 606 62 82") || strings.Contains(got, "0533") {
		t.Errorf("got %q", got)
	}
	// Without a public source nothing comes back.
	if got := NewMasker().Render("0216 606 6282", false); strings.Contains(got, "0216") {
		t.Errorf("got %q", got)
	}
}

// The rendered text can be JSON: a line break inside the value must not break it.
func TestRenderKeepsPublishedValuesOnOneLine(t *testing.T) {
	m := NewMasker()
	token := m.MaskPublished("Atatürk\nCaddesi No: 5")
	if !strings.HasPrefix(token, "[PII_ADDRESS_") {
		t.Fatalf("masked %q", token)
	}
	if got := m.Render(token, false); got != "Atatürk Caddesi No: 5" {
		t.Fatalf("got %q", got)
	}
}

func TestMaskUnpublishableKeepsContactDetailsOnly(t *testing.T) {
	got := MaskUnpublishable("Ayşe Hanım, 0216 606 6282, destek@example.com, TCKN 12345678901, kart 4111 1111 1111 1111")
	for text, want := range map[string]bool{"0216 606 6282": true, "destek@example.com": true, "Ayşe": false, "12345678901": false, "4111": false} {
		if strings.Contains(got, text) != want {
			t.Errorf("%q in %q, want %v", text, got, want)
		}
	}
}
