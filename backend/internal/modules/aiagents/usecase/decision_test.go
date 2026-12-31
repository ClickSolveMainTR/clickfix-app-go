package usecase

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/autoreply"
	deptmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/ai"
)

func TestDecide(t *testing.T) {
	source := []uuid.UUID{uuid.New()}
	for name, tc := range map[string]struct {
		reply           model.Reply
		grounded, cited bool
		want            verdict
	}{
		"sourced answer":              {reply: model.Reply{Text: "Kargo 2 gün sürer.", Confidence: 0.9, Citations: source}, grounded: true, cited: true, want: verdictAnswer},
		"system data answers":         {reply: model.Reply{Text: "Borcunuz 500 TL.", Confidence: 0.9}, grounded: true, want: verdictAnswer},
		"sourced part, rest a person": {reply: model.Reply{Text: "Kargo 2 gün sürer.", Confidence: 0.9, Handoff: true, Citations: source}, grounded: true, cited: true, want: verdictPartial},
		"unsure part":                 {reply: model.Reply{Text: "Kargo 2 gün sürer.", Confidence: 0.3, Handoff: true, Citations: source}, grounded: true, cited: true, want: verdictHandoff},
		"invented source":             {reply: model.Reply{Text: "Hangi cihazı kullanıyorsunuz?", Confidence: 0.9, Citations: source}, want: verdictHandoff},
		"question":                    {reply: model.Reply{Text: "Hangi cihazı kullanıyorsunuz?", Confidence: 0.3}, want: verdictChat},
		"question marked a handoff":   {reply: model.Reply{Text: "Hangi cihazı kullanıyorsunuz?", Confidence: 0.3, Handoff: true}, want: verdictHandoff},
		"unsourced fact":              {reply: model.Reply{Text: "Kargonuz yarın gelir.", Confidence: 0.9}, want: verdictHandoff},
		"masked value":                {reply: model.Reply{Text: "Bize [PII_EMAIL_a_1] yazın.", Confidence: 0.9, Citations: source}, grounded: true, cited: true, want: verdictHandoff},
		"empty":                       {reply: model.Reply{Confidence: 0.9, Citations: source}, grounded: true, cited: true, want: verdictHandoff},
	} {
		if got := decide(tc.reply, tc.grounded, tc.cited, 0.7); got != tc.want {
			t.Errorf("%s: %d want %d", name, got, tc.want)
		}
	}
}

// CF-264: a weakly sourced reply keeps its facts from the customer, not the
// sentence that says what the agent does not know.
func TestWeaklySourcedHandoffSaysWhatIsMissing(t *testing.T) {
	source := []uuid.UUID{uuid.New()}
	for text, want := range map[string]string{
		"Dosyayı metin biçimine çevirip yükleyin. Dönüş saatini şu an söyleyemiyorum.": "Dönüş saatini şu an söyleyemiyorum.",
		"Dosyayı metin biçimine çevirip yükleyin.":                                     "",
		// CF-265: test turn of 7 December.
		"Onayın telefonla mı yoksa bu konuşmadan yazılarak mı yapılacağına dair elimde bir bilgi yok; bunu ekibimiz size dönerken netleştirecektir. Saat değişikliği gerekirse önceden yazmanız yeterli.": "Onayın telefonla mı yoksa bu konuşmadan yazılarak mı yapılacağına dair elimde bir bilgi yok.",
	} {
		if got := handoffMessage(model.Reply{Text: text, Confidence: 0.4, Handoff: true, Citations: source}, verdictHandoff); got != want {
			t.Errorf("handoffMessage(%q)=%q want %q", text, got, want)
		}
	}
}

// A text without a source may go out only when it states nothing.
func TestChatOnly(t *testing.T) {
	for text, want := range map[string]bool{
		"Hangi cihazı kullanıyorsunuz?":                                                          true,
		"Merhaba, size nasıl yardımcı olabilirim?":                                               true,
		"Yaşadığınız sorun için üzgünüm. Ekranda hangi hata mesajını görüyorsunuz?":              true,
		"Anlıyorum, sizi doğru yönlendirebilmem için hangi sürümü kullandığınızı yazar mısınız?": true,
		"Rica ederim, iyi günler dilerim!":                                                       true,
		"Teşekkürler. Yazıcı USB ile mi yoksa ağ üzerinden mi bağlı?":                            true,
		"Which device are you using?":                                                            true,
		"İade 14 gün içinde yapılır, sipariş numaranız nedir?":                                   false,
		"İade ücretsiz yapılabilir, sipariş numaranız nedir?":                                    false,
		"Ayarlar menüsünden açın. Oldu mu?":                                                      false,
		"İadenizi başlattım, başka sorunuz var mı?":                                              false,
		"Detaylar www.example.com adresinde, baktınız mı?":                                       false,
		"Teşekkürler, kargonuz 2 gün içinde gelir.":                                              false,
		"Merhaba, kargonuz yarın gelir.":                                                         false,
		"Kargonuz yarın gelir.":                                                                  false,
		"Bilmiyorum":                                                                             false,
		"":                                                                                       false,
	} {
		if got := chatOnly(text); got != want {
			t.Errorf("chatOnly(%q)=%v want %v", text, got, want)
		}
	}
}

// CF-262 end to end: one question, the partial answer, the limit on
// questions and the courtesy.
func TestReplyOutcomes(t *testing.T) {
	const question = "Hangi cihazı kullanıyorsunuz?"
	const part = "Kargo 2 iş günü içinde teslim edilir."
	ctx := context.Background()
	for name, tc := range map[string]struct {
		reply      model.Reply
		cite       bool
		asked      int
		wantBot    string
		wantNotice string
		wantStatus string
		wantReason string
	}{
		"question": {reply: model.Reply{Text: question, Confidence: 0.4}, wantBot: question, wantStatus: "completed", wantReason: model.ReasonQuestion},
		"third question hands over": {reply: model.Reply{Text: question, Confidence: 0.4}, asked: maxQuestions,
			wantNotice: question + "\n\n" + autoreply.HandoffSentence("tr", true), wantStatus: "handoff", wantReason: model.ReasonNeedsPerson + model.HandoffNoticeSent},
		"courtesy": {reply: model.Reply{Text: "Rica ederim, iyi günler dilerim!", Confidence: 0.9}, wantBot: "Rica ederim, iyi günler dilerim!", wantStatus: "completed", wantReason: model.ReasonCourtesy},
		"part": {reply: model.Reply{Text: part, Confidence: 0.95, Handoff: true}, cite: true,
			wantNotice: part + "\n\n" + autoreply.HandoffSentence("tr", true), wantStatus: "handoff", wantReason: model.ReasonPartial + model.HandoffNoticeSent},
	} {
		t.Run(name, func(t *testing.T) {
			fake := &taskFake{}
			engine, org, actor, _ := fastFixture(t, fake)
			fake.reply = func(_ context.Context, req ai.Request, _ int) (ai.Result, error) {
				if !strings.Contains(req.Turns[0].Text, "source=s1") {
					t.Errorf("the sources carry no short label: %q", req.Turns[0].Text)
				}
				labels := []string{}
				if tc.cite {
					labels = []string{"s1"}
				}
				raw, _ := json.Marshal(map[string]any{"reply": tc.reply.Text, "summary": "s", "confidence": tc.reply.Confidence, "handoff": tc.reply.Handoff, "citation_ids": labels})
				return ai.Result{Text: string(raw)}, nil
			}
			c, msg := conversationFixture(t, engine, org)
			pool := engine.Repo.Billing.Pool
			for range tc.asked {
				if _, err := pool.Exec(ctx, `WITH m AS (INSERT INTO messages(organization_id,conversation_id,direction,sender_type,sender_contact_id,kind,status,content,created_at)
					VALUES($1,$2,'in','contact',$3,'text','received','önceki',now()) RETURNING id)
					INSERT INTO ai_agent_jobs(organization_id,conversation_id,message_id,task,status,reason) SELECT $1,$2,m.id,'reply','completed',$4 FROM m`, org, c.ID, c.ContactID, model.ReasonQuestion); err != nil {
					t.Fatal(err)
				}
			}
			if tc.asked > 0 {
				// The message under test is the newest one.
				if err := pool.QueryRow(ctx, `INSERT INTO messages(organization_id,conversation_id,direction,sender_type,sender_contact_id,kind,status,content)
					VALUES($1,$2,'in','contact',$3,'text','received','Hâlâ olmadı') RETURNING uuid`, org, c.ID, c.ContactID).Scan(&msg.Uuid); err != nil {
					t.Fatal(err)
				}
			}
			bot, poster := &textBot{}, &textPoster{pool: pool}
			svc := New(&repository.Store{Repository: engine.Repo.Billing}, engine, bot)
			svc.Notices = autoreply.New(engine.Repo.Billing.Q, poster, nil, nil, nil)
			saveConfig(t, svc, org, actor, nil)
			if err := svc.Inbound(ctx, org, msg.Uuid); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(bot.texts, "|"); got != tc.wantBot {
				t.Fatalf("answer %q want %q", got, tc.wantBot)
			}
			if got := strings.Join(poster.texts, "|"); got != tc.wantNotice {
				t.Fatalf("handoff message %q want %q", got, tc.wantNotice)
			}
			jobs, err := svc.Repo.Q.AIAgentJobs(ctx, db.AIAgentJobsParams{OrganizationID: org, Uuid: c.Uuid, Limit: 5})
			if err != nil || len(jobs) != 1+tc.asked || jobs[0].Status != tc.wantStatus || jobs[0].Reason != tc.wantReason {
				t.Fatalf("jobs=%+v err=%v", jobs, err)
			}
		})
	}
}

// A message the customer followed up on is answered by the newer message's
// job: no second answer and no handoff notice for the first one.
func TestNewerMessageSupersedesTheReply(t *testing.T) {
	ctx := context.Background()
	fake := &taskFake{}
	engine, org, actor, chunk := fastFixture(t, fake)
	c, msg := conversationFixture(t, engine, org)
	pool := engine.Repo.Billing.Pool
	answer := groundedReply(chunk)
	fake.reply = func(ctx context.Context, req ai.Request, turn int) (ai.Result, error) {
		if _, err := pool.Exec(ctx, `INSERT INTO messages(organization_id,conversation_id,direction,sender_type,sender_contact_id,kind,status,content)
			VALUES($1,$2,'in','contact',$3,'text','received','Bir de şunu soracağım')`, org, c.ID, c.ContactID); err != nil {
			t.Error(err)
		}
		return answer(ctx, req, turn)
	}
	bot, poster := &textBot{}, &textPoster{pool: pool}
	svc := New(&repository.Store{Repository: engine.Repo.Billing}, engine, bot)
	svc.Notices = autoreply.New(engine.Repo.Billing.Q, poster, nil, nil, nil)
	saveConfig(t, svc, org, actor, nil)
	if err := svc.Inbound(ctx, org, msg.Uuid); err != nil {
		t.Fatal(err)
	}
	if len(bot.texts) != 0 || len(poster.texts) != 0 {
		t.Fatalf("customer read %q %q", bot.texts, poster.texts)
	}
	jobs, err := svc.Repo.Q.AIAgentJobs(ctx, db.AIAgentJobsParams{OrganizationID: org, Uuid: c.Uuid, Limit: 5})
	if err != nil || len(jobs) != 1 || jobs[0].Status != "skipped" || jobs[0].Reason != model.ReasonSuperseded {
		t.Fatalf("jobs=%+v err=%v", jobs, err)
	}
}

// MCF-7: the customer keeps writing while every answer is prepared. Before
// the limit the newer message's job answers; past it this answer goes out.
func TestCustomerWhoKeepsWritingIsAnsweredPastTheWaitLimit(t *testing.T) {
	for name, tc := range map[string]struct {
		waited string
		limit  int32
		want   int
	}{
		"below the default limit":        {"40 seconds", 0, 0},
		"past the default limit":         {"70 seconds", 0, 1},
		"out of bounds uses the default": {"40 seconds", 5, 0},
		"past the organization's limit":  {"40 seconds", 30, 1},
		"below the organization's limit": {"70 seconds", 120, 0},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			fake := &taskFake{}
			engine, org, actor, chunk := fastFixture(t, fake)
			c, first := conversationFixture(t, engine, org)
			pool := engine.Repo.Billing.Pool
			write := func(text string) uuid.UUID {
				var id uuid.UUID
				if err := pool.QueryRow(ctx, `INSERT INTO messages(organization_id,conversation_id,direction,sender_type,sender_contact_id,kind,status,content)
					VALUES($1,$2,'in','contact',$3,'text','received',$4) RETURNING uuid`, org, c.ID, c.ContactID, text).Scan(&id); err != nil {
					t.Error(err)
				}
				return id
			}
			// The first message was never answered; the second one's job runs
			// when a third arrives.
			if _, err := pool.Exec(ctx, "UPDATE messages SET created_at=now()-$2::interval WHERE id=$1", first.ID, tc.waited); err != nil {
				t.Fatal(err)
			}
			second := write("Bir de kargo ücreti ne kadar")
			answer := groundedReply(chunk)
			fake.reply = func(ctx context.Context, req ai.Request, turn int) (ai.Result, error) {
				write("Orada mısınız?")
				return answer(ctx, req, turn)
			}
			bot := &textBot{}
			svc := New(&repository.Store{Repository: engine.Repo.Billing}, engine, bot)
			saveConfig(t, svc, org, actor, func(cfg *model.Config) { cfg.ReplyWaitLimit = tc.limit })
			if err := svc.Inbound(ctx, org, second); err != nil {
				t.Fatal(err)
			}
			if len(bot.texts) != tc.want {
				t.Fatalf("answers=%q want %d", bot.texts, tc.want)
			}
		})
	}
}

// The customer waits for the department prediction only when a department
// would change the answer.
func TestRoutesBeforeReply(t *testing.T) {
	ctx := context.Background()
	router := &deptRouter{candidates: []deptmodel.Candidate{{UUID: uuid.New(), Name: "Destek"}}}
	s := &Service{Departments: router}
	if s.routesBeforeReply(ctx, 1, db.Conversation{}) {
		t.Fatal("a department without its own AI settings or knowledge must not delay the answer")
	}
	router.candidates = append(router.candidates, deptmodel.Candidate{UUID: uuid.New(), Name: "Satış", ShapesReply: true})
	if !s.routesBeforeReply(ctx, 1, db.Conversation{}) {
		t.Fatal("a department that changes the answer has to be known first")
	}
	if s.routesBeforeReply(ctx, 1, db.Conversation{DepartmentID: pgtype.Int8{Int64: 7, Valid: true}}) {
		t.Fatal("a routed conversation needs no prediction")
	}
}

// The agent persona and a department's instructions fit into one run; they
// used to exceed the limit together and every reply failed.
func TestPersonaAndDepartmentInstructionsFitTogether(t *testing.T) {
	ctx := context.Background()
	fake := &taskFake{}
	engine, org, actor, chunk := fastFixture(t, fake)
	fake.reply = groundedReply(chunk)
	c, msg := conversationFixture(t, engine, org)
	var department int64
	if err := engine.Repo.Billing.Pool.QueryRow(ctx, "INSERT INTO departments(organization_id,name) VALUES($1,'Destek') RETURNING id", org).Scan(&department); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Repo.Billing.Pool.Exec(ctx, "UPDATE conversations SET department_id=$1 WHERE id=$2", department, c.ID); err != nil {
		t.Fatal(err)
	}
	bot := &textBot{}
	svc := New(&repository.Store{Repository: engine.Repo.Billing}, engine, bot)
	svc.Departments = &deptRouter{ai: db.GetDepartmentAIRow{Name: "Destek", AiEnabled: true, AiInstructions: strings.Repeat("Kibar ol. ", 390)}}
	saveConfig(t, svc, org, actor, func(cfg *model.Config) { cfg.Persona = strings.Repeat("Net yaz. ", 320) })
	if err := svc.Inbound(ctx, org, msg.Uuid); err != nil {
		t.Fatal(err)
	}
	if len(bot.texts) != 1 {
		t.Fatalf("answers=%q", bot.texts)
	}
}
