package usecase

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
)

func TestCustomerQuery(t *testing.T) {
	for name, tc := range map[string]struct {
		messages []string
		want     string
	}{
		"nothing":                   {nil, ""},
		"blank messages":            {[]string{" ", ""}, ""},
		"one message":               {[]string{"Kargo ücreti ne kadar?"}, "Kargo ücreti ne kadar?"},
		"a long one keeps it too":   {[]string{"Fatura?", "İndirim kodum çalışmıyor", "Yazdım, boşluk da bırakmadım ama yine aynı hatayı veriyor"}, "Yazdım, boşluk da bırakmadım ama yine aynı hatayı veriyor\nİndirim kodum çalışmıyor"},
		"a courtesy is skipped":     {[]string{"Kupam kırık geldi", "Tamam, teşekkürler", "Dün teslim aldım"}, "Dün teslim aldım\nKupam kırık geldi"},
		"a short one keeps context": {[]string{"Faturam nerede?", "Bornoza isim yazıyor musunuz?", "Peki ücreti ne kadar?"}, "Peki ücreti ne kadar?\nBornoza isim yazıyor musunuz?"},
		"an empty last message":     {[]string{"Mağaza pazar günü açık mı?", ""}, "Mağaza pazar günü açık mı?"},
	} {
		if got := CustomerQuery(tc.messages); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	long := CustomerQuery([]string{strings.Repeat("ş", 5000)})
	if len(long) != 4000 || !utf8.ValidString(long) {
		t.Errorf("a long message gives %d bytes", len(long))
	}
}

func TestLexicalQuery(t *testing.T) {
	for query, want := range map[string]string{
		"İade": "İade",
		"Peki ücreti ne kadar?\nBornoza isim yazıyor musunuz?": "ücreti Bornoza isim yazıyor",
		"Merhaba, kargo KARGO Kargo nerede":                    "kargo nerede",
		"[PII_EMAIL_abcdef_0] adresime fatura gelmedi":         "adresime fatura gelmedi",
		"ne kadar": "ne kadar",
		"bir1 iki2 üç3 dört4 beş5 altı6 yedi7 sekiz8 dokuz9 on10 onbir11 on122": "bir1 iki2 üç3 dört4 beş5 altı6 yedi7 sekiz8 dokuz9 on10",
	} {
		if got := lexicalQuery(query); got != want {
			t.Errorf("%q: %q, want %q", query, got, want)
		}
	}
}

type recordingLexical struct{ query string }

func (l *recordingLexical) Search(_ context.Context, _ int64, query, _ string, _ bool) ([]uuid.UUID, error) {
	l.query = query
	return nil, nil
}
func (l *recordingLexical) Replace(context.Context, int64, uuid.UUID, []Document) error { return nil }

// The word search gets the short query, the vector search the whole text.
func TestSearchSendsEachMethodItsOwnQuery(t *testing.T) {
	_, rag, org, _, _ := kbFixture(t)
	lexical, vector := &recordingLexical{}, &fakeEmbedding{}
	rag.Lexical, rag.Embedder = lexical, vector
	text := "Peki bunun için ücreti ne kadar acaba?\nBornoza isim yazıyor musunuz?"
	if _, err := rag.Search(context.Background(), org, text, "tr", true); err != nil {
		t.Fatal(err)
	}
	if lexical.query != "ücreti Bornoza isim yazıyor" || len(vector.input) != 1 || vector.input[0] != text {
		t.Fatalf("lexical %q, vector %q", lexical.query, vector.input)
	}
}
