package usecase

import (
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
)

func TestAsksForPerson(t *testing.T) {
	keywords := append(model.DefaultConfig().HandoffKeywords, "avukat", "gaz kokusu", "ağrı")
	for text, want := range map[string]bool{
		"temsilciye bağlar mısınız":                true,
		"Temsilcinizle konuşabilir miyim?":         true,
		"TEMSİLCİ":                                 true,
		"TEMSI\u0307LCI\u0307 lütfen":              true,
		"gerçek bir insanla görüşmek istiyorum":    true,
		"İNSANLA GÖRÜŞMEK İSTİYORUM":               true,
		"insan ile konuşabilir miyim":              true,
		"insan istiyorum":                          true,
		"beni bir insana bağlayın":                 true,
		"İnsan!":                                   true,
		"I want to talk to an agent":               true,
		"Avukatım sizinle görüşecek":               true,
		"Mutfakta GAZ KOKUSU var":                  true,
		"insanlar bu ürünü seviyor mu":             false,
		"insanlarla konuşurken mikrofon kesiliyor": false,
		"iade nasıl yapılır":                       false,
		"insansız hava aracı satıyor musunuz":      false,
		"dün bir insansız mağazadan aldım":         false,
		"çağrı merkezi saat kaçta açılıyor":        false,
		"reagent stokta var mı":                    false,
		"":                                         false,
	} {
		if got := asksForPerson(keywords, text); got != want {
			t.Errorf("asksForPerson(%q) = %v, want %v", text, got, want)
		}
	}
	if asksForPerson([]string{"", " "}, "merhaba") {
		t.Error("an empty keyword must not match")
	}
}
