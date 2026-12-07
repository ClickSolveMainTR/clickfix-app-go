package ai

import (
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
)

// garble reads the UTF-8 bytes of text through a one-byte code page, the
// way the model wrote some words of its replies.
func garble(text string, page *charmap.Charmap) string {
	var out strings.Builder
	for _, b := range []byte(text) {
		out.WriteRune(page.DecodeByte(b))
	}
	return out.String()
}

// CF-266: garbled words of a model reply are read back; a word that cannot
// be read back makes the whole reply unusable, and clean text is untouched.
func TestRepairMojibake(t *testing.T) {
	for text, want := range map[string]struct {
		text string
		ok   bool
	}{
		// Replies stored on 4–7 December.
		"Temsilcinin ne zaman dÃ¶neceÄŸine dair size bir sÃ¼re sÃ¶yleyemiyorum.": {"Temsilcinin ne zaman döneceğine dair size bir süre söyleyemiyorum.", true},
		"Verdiğiniz firma adÄ±, silinecek kayÄ±tlar ekibe iletildi.":             {"Verdiğiniz firma adı, silinecek kayıtlar ekibe iletildi.", true},
		"Ekibin ne zaman döneceğini ve sertifikanÄązÄąn durumunu bilmiyorum.":    {"Ekibin ne zaman döneceğini ve sertifikanızın durumunu bilmiyorum.", true},
		// A lost continuation byte cannot be read back.
		"Ä°ade ve deÄiÅim iÅlemleri kasadan yapılır.": {"", false},
		// Clean Turkish and English stay as they are.
		"Üşüdüm, çok güzel. Öğle arası İstanbul'da, Ğ ve Ş harfleri, hâlâ kâr.": {"Üşüdüm, çok güzel. Öğle arası İstanbul'da, Ğ ve Ş harfleri, hâlâ kâr.", true},
		"Your order ships tomorrow.": {"Your order ships tomorrow.", true},
		"":                           {"", true},
	} {
		got, ok := RepairMojibake(text)
		if ok != want.ok || (ok && got != want.text) {
			t.Errorf("RepairMojibake(%q)=%q,%v want %q,%v", text, got, ok, want.text, want.ok)
		}
	}
	// Any Turkish text garbled through either code page comes back whole,
	// next to words that were not garbled.
	for page, text := range map[*charmap.Charmap]string{
		charmap.Windows1252: "Değişim fişi için iade süresi; Çarşamba ÖĞLEDEN sonra Şube Üstü, İzmir ılık.",
		charmap.ISO8859_2:   "Sertifikanızın İçin çözüm ürün kartı.",
	} {
		words := strings.Fields(text)
		for i := range words {
			if i%2 == 0 {
				words[i] = garble(words[i], page)
			}
		}
		garbled := strings.Join(words, " ")
		if got, ok := RepairMojibake(garbled); !ok || got != text {
			t.Errorf("RepairMojibake(%q)=%q,%v want %q", garbled, got, ok, text)
		}
	}
}
