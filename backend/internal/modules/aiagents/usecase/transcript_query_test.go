package usecase

import (
	"context"
	"strings"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/repository"
	kbmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/vectorstore"
	"github.com/google/uuid"
)

func TestTranscriptQuery(t *testing.T) {
	for transcript, want := range map[string]string{
		"Customer: Kargom nerede kaldı acaba, üç gün oldu":                                        "Kargom nerede kaldı acaba, üç gün oldu",
		"contact: Masa\nbot: 2 yıl garantili\ncontact: Pazar günü mağaza açık mı\nbilir misiniz?": "Pazar günü mağaza açık mı\nbilir misiniz?\nMasa",
		"Müşteri: Bornoza isim yazıyor musunuz?\nBot: Evet.\nMüşteri: Ücreti ne kadar?":           "Ücreti ne kadar?\nBornoza isim yazıyor musunuz?",
		"Kargo ücreti nedir":                 "",
		"agent: Merhaba\nnot: müşteri aradı": "",
	} {
		if got := transcriptQuery(transcript); got != want {
			t.Errorf("%q\n got %q\nwant %q", transcript, got, want)
		}
	}
}

type querySources struct {
	fakeSources
	queries chan string
}

func (s querySources) SearchScoped(ctx context.Context, scope vectorstore.Scope, query, locale string, public bool) ([]kbmodel.Citation, error) {
	s.queries <- query
	return s.fakeSources.SearchScoped(ctx, scope, query, locale, public)
}

// MCF-10: a live reply searches for the customer's question and the message
// before it (the fixture's "Question from ..."), never for what
// the AI or an agent wrote, prefetched (concurrency 3) or not (1).
func TestReplySearchesForTheCustomersQuestion(t *testing.T) {
	ctx := context.Background()
	for _, concurrency := range []int{3, 1} {
		fake := &taskFake{}
		engine, org, actor, chunk := fastFixture(t, fake)
		fake.reply = groundedReply(chunk)
		sources := querySources{engine.RAG.(fakeSources), make(chan string, 8)}
		engine.RAG = sources
		c, _ := conversationFixture(t, engine, org)
		pool := engine.Repo.Billing.Pool
		if _, err := pool.Exec(ctx, "UPDATE ai_policies SET concurrency=$2 WHERE organization_id=$1", org, concurrency); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO messages(organization_id,conversation_id,direction,sender_type,kind,status,content)
			VALUES($1,$2,'out','bot','text','sent','Masalarımız iki yıl garantilidir')`, org, c.ID); err != nil {
			t.Fatal(err)
		}
		var last uuid.UUID
		if err := pool.QueryRow(ctx, `INSERT INTO messages(organization_id,conversation_id,direction,sender_type,sender_contact_id,kind,status,content)
			VALUES($1,$2,'in','contact',$3,'text','received','Pazar günü mağazanız açık mı') RETURNING uuid`, org, c.ID, c.ContactID).Scan(&last); err != nil {
			t.Fatal(err)
		}
		bot := &textBot{}
		svc := New(&repository.Store{Repository: engine.Repo.Billing}, engine, bot)
		saveConfig(t, svc, org, actor, nil)
		if err := svc.Inbound(ctx, org, last); err != nil {
			t.Fatal(err)
		}
		if len(bot.texts) != 1 || len(sources.queries) != 1 {
			t.Fatalf("concurrency %d: answers %q, %d searches", concurrency, bot.texts, len(sources.queries))
		}
		if got := <-sources.queries; !strings.HasPrefix(got, "Pazar günü mağazanız açık mı\nQuestion from ") || strings.Contains(got, "garantilidir") {
			t.Fatalf("concurrency %d: searched for %q", concurrency, got)
		}
	}
}
