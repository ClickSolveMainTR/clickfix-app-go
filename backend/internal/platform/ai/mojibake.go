package ai

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// The model sometimes writes words of its reply as UTF-8 read through a
// one-byte code page: "döneceğine" comes out as "dÃ¶neceÄŸine"
// (Windows-1252) or "sertifikanızın" as "sertifikanÄązÄąn" (ISO-8859-2),
// next to words that are fine (CF-266). Such text reached customers as is.

// mojibakePages are the code pages seen in those replies.
var mojibakePages = []*charmap.Charmap{charmap.Windows1252, charmap.ISO8859_2}

// mojibakeLead and mojibakeTail are what a lead byte and a continuation
// byte (0x80–0xBF) of UTF-8 become in one of mojibakePages. The leads are
// those of Turkish and English letters (0xC2–0xC5: â ç ö ü ğ ı ş and their
// capitals); they read as Â Ã Ä Å Ă Ĺ, which no Turkish or English word
// holds, while Ç, Ö or Ü (other leads) are plain Turkish letters.
var mojibakeLead, mojibakeTail = func() (lead, tail map[rune]bool) {
	lead, tail = map[rune]bool{}, map[rune]bool{}
	for _, page := range mojibakePages {
		for b := 0x80; b <= 0xC5; b++ {
			r := page.DecodeByte(byte(b))
			if r == utf8.RuneError || unicode.IsControl(r) {
				continue
			}
			if b >= 0xC2 {
				lead[r] = true
			} else if b <= 0xBF {
				tail[r] = true
			}
		}
	}
	return lead, tail
}()

// garbledMark is what never stands inside a Turkish or English word: Ã, Ä
// or Å after a letter. A word whose continuation byte was lost
// ("deÄiÅim") still shows it.
func garbledMark(word string) bool {
	prev := rune(0)
	for _, r := range word {
		if (r == 'Ã' || r == 'Ä' || r == 'Å') && unicode.IsLetter(prev) {
			return true
		}
		prev = r
	}
	return false
}

// mojibakePair reports whether word holds a lead and a continuation
// character side by side.
func mojibakePair(word string) bool {
	prev := rune(0)
	for _, r := range word {
		if mojibakeLead[prev] && mojibakeTail[r] {
			return true
		}
		prev = r
	}
	return false
}

// repairWord reads word back as the bytes of a code page; ok is false when
// no page gives valid UTF-8 free of control characters.
func repairWord(word string) (string, bool) {
	for _, page := range mojibakePages {
		raw, err := page.NewEncoder().String(word)
		if err != nil || !utf8.ValidString(raw) {
			continue
		}
		if strings.IndexFunc(raw, unicode.IsControl) >= 0 || mojibakePair(raw) || garbledMark(raw) {
			continue
		}
		return raw, true
	}
	return word, false
}

// RepairMojibake repairs the garbled words of a model reply. ok is false
// when a garbled word cannot be read back: the text must not reach anyone.
// Text without garbled words comes back unchanged.
func RepairMojibake(text string) (string, bool) {
	if !strings.ContainsFunc(text, func(r rune) bool { return mojibakeLead[r] }) {
		return text, true
	}
	var out strings.Builder
	ok := true
	start := -1
	flush := func(end int) {
		word := text[start:end]
		if mojibakePair(word) || garbledMark(word) {
			fixed, fine := repairWord(word)
			ok = ok && fine
			word = fixed
		}
		out.WriteString(word)
		start = -1
	}
	for i, r := range text {
		if unicode.IsSpace(r) {
			if start >= 0 {
				flush(i)
			}
			out.WriteRune(r)
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		flush(len(text))
	}
	return out.String(), ok
}
