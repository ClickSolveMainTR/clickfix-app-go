package notifications

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/content"
	notifusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/notifications/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakeLookup struct {
	assignee *int64
	sla      SLARecipients
}

func (f fakeLookup) SLARecipients(context.Context, int64, int64) (SLARecipients, error) {
	return f.sla, nil
}

func (f fakeLookup) Conversation(context.Context, int64, int64) (ConversationInfo, error) {
	return ConversationInfo{
		UUID: uuid.MustParse("6f1d2c1e-9b0a-4f53-9a4e-2f8c7d0e5b11"), Number: 42, Subject: "Fatura", AssigneeUserID: f.assignee,
		Customer: "Deniz Kaya", ChannelType: "whatsapp", LastMessage: "Son mesaj", Timezone: "Europe/Istanbul",
	}, nil
}

func (fakeLookup) UserName(context.Context, int64) string { return "Ali Veli" }

func (fakeLookup) BreakGlass(context.Context, int64, uuid.UUID) (BreakGlassInfo, error) {
	return BreakGlassInfo{
		UserID: 3, UserName: "Ali Veli", Reason: "Proje yöneticisine ulaşılamıyor", Timezone: "Europe/Istanbul",
		ExpiresAt: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC), AdminIDs: []int64{3, 4, 5},
	}, nil
}

func (f fakeLookup) Alert(_ context.Context, org int64, _ uuid.UUID) (AlertInfo, error) {
	about := int64(3)
	info := AlertInfo{Rule: "mass_delete", UserID: &about, UserName: "Ali Veli", Count: 24, At: time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC), Timezone: "Europe/Istanbul", ReaderIDs: []int64{3, 4, 5}}
	if org == 2 {
		info.ReaderIDs = []int64{3}
	}
	return info, nil
}

// Whoever reads the audit log hears of an alarm, but the person it is about
// only when there is nobody else; the push names nobody (TMS-86).
func TestAlertNotice(t *testing.T) {
	for org, want := range map[int64][]int64{1: {4, 5}, 2: {3}} {
		ev, err := events.NewDomain(events.WorkAlertRaised, org, events.WorkPayload{EntityUUID: uuid.New()})
		if err != nil {
			t.Fatal(err)
		}
		in, err := notifyInput(context.Background(), fakeLookup{}, nil, ev)
		if err != nil || in == nil || !slices.Equal(in.UserIDs, want) || in.ActionURL != "/work/audit?tab=alerts" {
			t.Fatalf("input = %+v, %v", in, err)
		}
		for _, lang := range []string{"tr", "en"} {
			for _, rule := range []string{"audit_export", "audit_read", "mass_grant", "mass_delete", "broken_chain"} {
				in.Vars["rule"] = rule
				m, ok := content.Build(in.Event, lang, in.Vars, time.Now())
				if !ok || strings.Contains(m.Lead, "Ali Veli") != (rule != "broken_chain") || !strings.Contains(m.Title, "·") || len(m.Details) != 2 || len(m.Actions) != 1 {
					t.Errorf("%s %s: message = %+v", lang, rule, m)
				}
				if push := m.Push.Title + m.Push.Body; push == "" || strings.Contains(push, "Ali Veli") {
					t.Errorf("%s: push = %+v", lang, m.Push)
				}
			}
		}
	}
	if !slices.Contains(EventConsumer(nil, fakeLookup{}, nil).Events, events.WorkAlertRaised) {
		t.Error("the consumer does not listen")
	}
}

// The other admins hear who opened break-glass access, until when and why; the
// push says neither who nor why (TMS-13).
func (fakeLookup) RetentionDue(context.Context, int64) (RetentionInfo, error) {
	return RetentionInfo{At: time.Date(2027, 1, 8, 0, 0, 0, 0, time.UTC), Count: 12, Timezone: "Europe/Istanbul", AdminIDs: []int64{3, 4}}, nil
}

func (fakeLookup) Destroyed(context.Context, int64, uuid.UUID) (RetentionInfo, error) {
	return RetentionInfo{At: time.Date(2027, 1, 8, 3, 0, 0, 0, time.UTC), Count: 11, Timezone: "Europe/Istanbul", AdminIDs: []int64{3}}, nil
}

// Everybody with tenant.work.admin hears of a run before and after it (TMS-83).
func TestRetentionNotices(t *testing.T) {
	for name, want := range map[string]struct {
		users []int64
		count string
	}{
		events.WorkRetentionScheduled: {[]int64{3, 4}, "12"},
		events.WorkRetentionCompleted: {[]int64{3}, "11"},
	} {
		ev, err := events.NewDomain(name, 1, events.WorkPayload{EntityUUID: uuid.New()})
		if err != nil {
			t.Fatal(err)
		}
		in, err := notifyInput(context.Background(), fakeLookup{}, nil, ev)
		if err != nil || in == nil || !slices.Equal(in.UserIDs, want.users) || in.Vars["count"] != want.count || in.ActionURL != workRetentionURL {
			t.Errorf("%s: %+v, %v", name, in, err)
		}
		if !slices.Contains(EventConsumer(nil, fakeLookup{}, nil).Events, name) {
			t.Errorf("%s is not consumed", name)
		}
	}
}

// The morning summary (CF-296) goes to its one person, once a day, with
// counts only: nothing a lock screen may not show.
func TestMorningSummaryNotice(t *testing.T) {
	summary := uuid.New()
	ev, err := events.NewDomain(events.WorkMorningSummaryReady, 1, events.WorkMorningSummaryPayload{
		SummaryUUID: summary, UserID: 9, Day: "2027-01-04", Requests: 3, Ready: 2, Attention: 1, Approvals: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	in, err := notifyInput(context.Background(), fakeLookup{}, nil, ev)
	if err != nil || in == nil || !slices.Equal(in.UserIDs, []int64{9}) || in.ActionURL != "/work/morning-summary" || in.DedupeKey != ev.Name+":"+summary.String() {
		t.Fatalf("input = %+v, %v", in, err)
	}
	for _, lang := range []string{"tr", "en"} {
		m, ok := content.Build(in.Event, lang, in.Vars, time.Now())
		// No pull request: no line for it.
		if !ok || len(m.Details) != 4 || m.Details[0].Value != "3" || len(m.Actions) != 1 || m.Push.Title == "" || m.Push.Body == "" {
			t.Errorf("%s: message = %+v", lang, m)
		}
	}
	if !slices.Contains(EventConsumer(nil, fakeLookup{}, nil).Events, events.WorkMorningSummaryReady) {
		t.Error("the consumer does not listen")
	}
}

// An overdue task (CF-297) goes to the managers who still see it, once per
// due date; the push carries no title.
func TestOverdueNotice(t *testing.T) {
	task := uuid.New()
	ev, err := events.NewDomain(events.WorkTaskOverdue, 1, events.WorkTaskOverduePayload{TaskUUID: task, DueDate: "2027-01-03", UserIDs: []int64{4, 5, 4, 6}})
	if err != nil {
		t.Fatal(err)
	}
	lookup := fakeTaskLookup{tasks: map[uuid.UUID]TaskInfo{task: {Title: "Gizli başlık", ProjectName: "Portal"}}, canView: map[int64]bool{4: true, 6: true}}
	in, err := notifyInput(context.Background(), fakeLookup{}, lookup, ev)
	if err != nil || in == nil || !slices.Equal(in.UserIDs, []int64{4, 6}) || in.ActionURL != "/work/tasks/"+task.String() || in.DedupeKey != ev.Name+":"+task.String()+":2027-01-03" {
		t.Fatalf("input = %+v, %v", in, err)
	}
	for _, lang := range []string{"tr", "en"} {
		m, ok := content.Build(in.Event, lang, in.Vars, time.Now())
		if !ok || len(m.Actions) != 1 || m.Push.Title == "" || strings.Contains(m.Push.Title+m.Push.Body, "Gizli") || !slices.ContainsFunc(m.Details, func(d content.Detail) bool { return d.Value == "2027-01-03" }) {
			t.Errorf("%s: message = %+v", lang, m)
		}
	}
	// Nobody who may see it: nothing.
	if in, err := notifyInput(context.Background(), fakeLookup{}, fakeTaskLookup{tasks: lookup.tasks, canView: map[int64]bool{}}, ev); err != nil || in != nil {
		t.Fatalf("unseen = %+v, %v", in, err)
	}
	if !slices.Contains(EventConsumer(nil, fakeLookup{}, nil).Events, events.WorkTaskOverdue) {
		t.Error("the consumer does not listen")
	}
}

func TestBreakGlassNotice(t *testing.T) {
	ev, err := events.NewDomain(events.WorkBreakGlassStarted, 1, events.WorkPayload{EntityUUID: uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	in, err := notifyInput(context.Background(), fakeLookup{}, nil, ev)
	if err != nil || in == nil || !slices.Equal(in.UserIDs, []int64{4, 5}) {
		t.Fatalf("input = %+v, %v", in, err)
	}
	for _, lang := range []string{"tr", "en"} {
		m, ok := content.Build(in.Event, lang, in.Vars, time.Now())
		if !ok || !strings.Contains(m.Lead, "Ali Veli") || m.Quote != "Proje yöneticisine ulaşılamıyor" || len(m.Details) != 1 || !strings.Contains(m.Details[0].Value, map[string]string{"tr": "13:00", "en": "1:00 PM"}[lang]) {
			t.Errorf("%s: message = %+v", lang, m)
		}
		if push := m.Push.Title + m.Push.Body; push == "" || strings.Contains(push, "Ali Veli") || strings.Contains(push, "ulaşılamıyor") {
			t.Errorf("%s: push = %+v", lang, m.Push)
		}
	}
	if !slices.Contains(EventConsumer(nil, fakeLookup{}, nil).Events, events.WorkBreakGlassStarted) {
		t.Error("the consumer does not listen")
	}
}

func TestNotifyInputMapsEvents(t *testing.T) {
	assignee := int64(7)
	lookup := fakeLookup{assignee: &assignee}
	ctx := context.Background()

	ev, _ := events.NewDomain(events.MessageReceived, 1, events.MessagePayload{
		ConversationRef: events.ConversationRef{ConversationID: 9}, Direction: "inbound", SenderType: "contact", Preview: "Selam",
	})
	in, err := notifyInput(ctx, lookup, nil, ev)
	if err != nil || in == nil || len(in.UserIDs) != 1 || in.UserIDs[0] != 7 || in.Vars["number"] != "42" || in.Vars["preview"] != "Selam" {
		t.Fatalf("message.received -> %+v %v", in, err)
	}
	if in.ActionURL != "/inbox?c=6f1d2c1e-9b0a-4f53-9a4e-2f8c7d0e5b11" {
		t.Fatalf("action url %q", in.ActionURL)
	}

	private, _ := events.NewDomain(events.MessageReceived, 1, events.MessagePayload{ConversationRef: events.ConversationRef{ConversationID: 9}, Private: true})
	if in, _ := notifyInput(ctx, lookup, nil, private); in != nil {
		t.Fatal("private notes do not notify as messages")
	}

	mention, _ := events.NewDomain(events.ConversationMentioned, 1, events.MentionPayload{
		ConversationRef: events.ConversationRef{ConversationID: 9}, AuthorUserID: 3, MentionedUserIDs: []int64{3, 4, 5},
	})
	in, err = notifyInput(ctx, lookup, nil, mention)
	if err != nil || len(in.UserIDs) != 2 || in.Vars["actor"] != "Ali Veli" {
		t.Fatalf("mention -> %+v %v", in, err)
	}

	unassigned := fakeLookup{}
	ev2, _ := events.NewDomain(events.SLABreached, 1, events.SLAPayload{TargetType: "conversation", TargetID: 9, Metric: "first_response"})
	in, err = notifyInput(ctx, unassigned, nil, ev2)
	if err != nil || in == nil || len(in.UserIDs) != 0 || in.Vars["target"] != "#42" {
		t.Fatalf("sla without assignee -> %+v %v", in, err)
	}

	noOrg := events.New(events.MessageReceived)
	if in, _ := notifyInput(ctx, lookup, nil, noOrg); in != nil {
		t.Fatal("platform events without organization are ignored")
	}
}

// TestInboxEventsNotify: the inbox publishes plural event names; the
// consumer turns them into the catalog events with the conversation facts
// (CF-157).
func TestInboxEventsNotify(t *testing.T) {
	assignee := int64(7)
	lookup := fakeLookup{assignee: &assignee}
	ctx := context.Background()
	convID := int64(9)
	at := time.Date(2026, 11, 2, 10, 3, 0, 0, time.UTC)

	msg := events.New(events.MessagesReceived).WithTenant(1).WithEntity("conversation", &convID, nil).WithPayload(map[string]any{"channel_type": "whatsapp"})
	msg.OccurredAt = at
	in, err := notifyInput(ctx, lookup, nil, msg)
	if err != nil || in == nil || in.Event != events.MessageReceived || len(in.UserIDs) != 1 || in.UserIDs[0] != 7 {
		t.Fatalf("messages.received -> %+v %v", in, err)
	}
	if in.Vars["customer"] != "Deniz Kaya" || in.Vars["channel"] != "whatsapp" || in.Vars["preview"] != "Son mesaj" || in.Vars["url"] == "" {
		t.Fatalf("vars %v", in.Vars)
	}
	// A burst of messages in the same window shares one dedupe key.
	later := msg
	later.OccurredAt = at.Add(time.Minute)
	in2, _ := notifyInput(ctx, lookup, nil, later)
	if in.DedupeKey == "" || in.DedupeKey != in2.DedupeKey {
		t.Fatalf("dedupe keys %q %q", in.DedupeKey, in2.DedupeKey)
	}
	next := msg
	next.OccurredAt = at.Add(10 * time.Minute)
	if in3, _ := notifyInput(ctx, lookup, nil, next); in3.DedupeKey == in.DedupeKey {
		t.Fatal("a later window notifies again")
	}

	survey := events.New(events.SurveyResponded).WithTenant(1).WithEntity("conversation", &convID, nil).WithPayload(map[string]any{"kind": "csat", "score": float64(2)})
	in, err = notifyInput(ctx, lookup, nil, survey)
	if err != nil || in == nil || in.Event != events.CSATSubmitted || in.Vars["rating"] != "2" || in.UserIDs[0] != 7 {
		t.Fatalf("surveys.responded -> %+v %v", in, err)
	}
	nps := events.New(events.SurveyResponded).WithTenant(1).WithEntity("conversation", &convID, nil).WithPayload(map[string]any{"kind": "nps", "score": float64(9)})
	if in, _ := notifyInput(ctx, lookup, nil, nps); in != nil {
		t.Fatal("only CSAT notifies")
	}

	due := at.Add(30 * time.Minute)
	sla, _ := events.NewDomain(events.SLAWarning, 1, events.SLAPayload{TargetType: "conversation", TargetID: 9, Metric: "first_response", DueAt: due})
	in, _ = notifyInput(ctx, lookup, nil, sla)
	if in.Vars["due"] != due.Format(time.RFC3339) || in.Vars["customer"] != "Deniz Kaya" || in.Vars["metric"] != "first_response" {
		t.Fatalf("sla vars %v", in.Vars)
	}
}

// The assignee and the leads are warned; a breach reaches the managers too. A
// warning nobody would get goes to the managers (TMS-53).
func TestSLARecipientsByThreshold(t *testing.T) {
	assignee := int64(7)
	all := SLARecipients{LeadIDs: []int64{8}, ManagerIDs: []int64{9}}
	for _, tc := range []struct {
		name            string
		lookup          fakeLookup
		warning, breach []int64
	}{
		{"everybody", fakeLookup{&assignee, all}, []int64{7, 8}, []int64{7, 8, 9}},
		{"unassigned", fakeLookup{nil, all}, []int64{8}, []int64{8, 9}},
		{"no lead", fakeLookup{&assignee, SLARecipients{ManagerIDs: []int64{9}}}, []int64{7}, []int64{7, 9}},
		{"only a manager", fakeLookup{nil, SLARecipients{ManagerIDs: []int64{9}}}, []int64{9}, []int64{9}},
		{"nobody", fakeLookup{}, nil, nil},
	} {
		for event, want := range map[string][]int64{events.SLAWarning: tc.warning, events.SLABreached: tc.breach} {
			ev, _ := events.NewDomain(event, 1, events.SLAPayload{TargetType: "conversation", TargetID: 9, Metric: "resolution"})
			in, err := notifyInput(context.Background(), tc.lookup, nil, ev)
			if err != nil || !slices.Equal(in.UserIDs, want) {
				t.Errorf("%s, %s: got %+v %v, want %v", tc.name, event, in, err, want)
			}
		}
	}
}

func TestConsumerListensToInboxNames(t *testing.T) {
	c := EventConsumer(nil, fakeLookup{}, nil)
	for _, name := range []string{events.MessagesReceived, events.SurveyResponded, events.SLAWarning} {
		found := false
		for _, e := range c.Events {
			found = found || e == name
		}
		if !found {
			t.Fatalf("consumer does not listen to %s", name)
		}
	}
	for _, e := range c.Events {
		if e == "exports.ready" || e == "appointment.booked" {
			t.Fatalf("consumer must not subscribe to %s (enqueued directly)", e)
		}
	}
}

func TestNearestDue(t *testing.T) {
	a := pgtype.Timestamptz{Time: time.Unix(100, 0), Valid: true}
	b := pgtype.Timestamptz{Time: time.Unix(200, 0), Valid: true}
	if got := nearestDue(false, a, pgtype.Timestamptz{}, b); got == nil || !got.Equal(a.Time) {
		t.Fatalf("first response pending: %v", got)
	}
	if got := nearestDue(true, a, pgtype.Timestamptz{}, b); got == nil || !got.Equal(b.Time) {
		t.Fatalf("after the first response the first-response deadline no longer counts: %v", got)
	}
	if got := nearestDue(true, pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{}); got != nil {
		t.Fatal("no deadline")
	}
}

func TestWithoutDropsActor(t *testing.T) {
	if got := without([]int64{1, 2, 1, 3}, 1); len(got) != 2 || got[0] != 2 || got[1] != 3 {
		t.Fatalf("without = %v", got)
	}
}

type fakeTaskLookup struct {
	tasks   map[uuid.UUID]TaskInfo
	canView map[int64]bool
	// comments are the texts by uuid.
	comments map[uuid.UUID]string
	requests map[uuid.UUID]AccessRequestInfo
	// announcements by message uuid.
	announcements map[uuid.UUID]AnnouncementInfo
}

func (f fakeTaskLookup) Announcement(_ context.Context, _ int64, _, message uuid.UUID) (AnnouncementInfo, bool, error) {
	info, ok := f.announcements[message]
	return info, ok, nil
}

func (f fakeTaskLookup) AccessRequest(_ context.Context, _ int64, request uuid.UUID) (AccessRequestInfo, bool, error) {
	info, ok := f.requests[request]
	return info, ok, nil
}

// TestAccessRequestNotifications: a request goes to who can decide, the
// decision to who asked (TMS-62).
func TestAccessRequestNotifications(t *testing.T) {
	id := uuid.New()
	base := AccessRequestInfo{
		Status: "pending", UserID: 7, UserName: "Ayşe Yılmaz", DeciderIDs: []int64{4, 5}, ProjectName: "Portal", Role: "editor", Days: 7,
		Reason: "Hata ayıklamam gerekiyor", DecisionReason: "Başka ekip bakıyor", Timezone: "Europe/Istanbul",
		ExpiresAt: time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC),
	}
	const created, approved, rejected = events.WorkAccessRequestCreated, events.WorkAccessRequestApproved, events.WorkAccessRequestRejected
	for _, c := range []struct {
		name, event, status string
		private             bool
		people              []int64
		has, hasNot         []string
	}{
		{"new", created, "pending", false, []int64{4, 5}, []string{"Ayşe Yılmaz", "Portal", "Hata ayıklamam", "Düzenleyen", "7 gün"}, nil},
		{"new, private", created, "pending", true, []int64{4, 5}, []string{"Ayşe Yılmaz", "Portal"}, []string{"Hata ayıklamam"}},
		{"taken back", created, "cancelled", false, nil, nil, nil},
		{"approved", approved, "approved", false, []int64{7}, []string{"Portal", "Düzenleyen", "13:00"}, nil},
		{"rejected", rejected, "rejected", false, []int64{7}, []string{"Başka ekip"}, []string{"Portal"}},
		{"rejected, private", rejected, "rejected", true, []int64{7}, nil, []string{"Portal", "Başka ekip"}},
	} {
		info := base
		info.Status, info.Private = c.status, c.private
		ev, err := events.NewDomain(c.event, 1, events.WorkPayload{EntityUUID: id})
		if err != nil {
			t.Fatal(err)
		}
		in, err := notifyInput(context.Background(), fakeLookup{}, fakeTaskLookup{requests: map[uuid.UUID]AccessRequestInfo{id: info}}, ev)
		if err != nil {
			t.Fatal(err)
		}
		if c.people == nil {
			if in != nil {
				t.Errorf("%s: %+v", c.name, in)
			}
			continue
		}
		if in == nil || !slices.Equal(in.UserIDs, c.people) {
			t.Fatalf("%s: input = %+v", c.name, in)
		}
		url := "/work/approvals"
		if c.event != created {
			url += "?tab=mine"
		}
		m, ok := content.Build(in.Event, "tr", in.Vars, time.Now())
		if in.ActionURL != url || len(m.Actions) != 1 || m.Actions[0].URL != url || m.Actions[0].Label != "Talebi aç" {
			t.Errorf("%s: opens %q, actions = %+v", c.name, in.ActionURL, m.Actions)
		}
		text := m.Title + m.Lead + m.Quote
		for _, d := range m.Details {
			text += d.Value
		}
		for _, s := range c.has {
			if !ok || !strings.Contains(text, s) {
				t.Errorf("%s: %q is not in %q", c.name, s, text)
			}
		}
		for _, s := range c.hasNot {
			if strings.Contains(text, s) {
				t.Errorf("%s: %q is in %q", c.name, s, text)
			}
		}
		if push := m.Push.Title + m.Push.Body; push == "" || strings.Contains(push, "Portal") || strings.Contains(push, "Ayşe") {
			t.Errorf("%s: push = %q", c.name, push)
		}
	}
}

func (f fakeTaskLookup) Task(_ context.Context, _ int64, task uuid.UUID) (TaskInfo, bool, error) {
	info, ok := f.tasks[task]
	return info, ok, nil
}

func (f fakeTaskLookup) CanView(_ context.Context, _ int64, userID int64, _ uuid.UUID) (bool, error) {
	if f.canView == nil {
		return true, nil
	}
	return f.canView[userID], nil
}

func (f fakeTaskLookup) Comment(_ context.Context, _ int64, comment uuid.UUID) (string, bool, error) {
	text, ok := f.comments[comment]
	return text, ok, nil
}

// TestWorkCommentNotifications: everybody a comment mentions is told, except
// the author and who cannot see the task (TMS-24).
func TestWorkCommentNotifications(t *testing.T) {
	ctx, task, comment, author := context.Background(), uuid.New(), uuid.New(), int64(3)
	lookup := fakeTaskLookup{
		tasks:    map[uuid.UUID]TaskInfo{task: {Title: "Giriş", ProjectName: "Çekirdek", Status: "todo"}},
		comments: map[uuid.UUID]string{comment: "bakar mısın?"},
		canView:  map[int64]bool{author: true, 7: true, 8: true},
	}
	run := func(l fakeTaskLookup, name string, id uuid.UUID, people ...int64) *notifusecase.NotifyInput {
		t.Helper()
		ev, err := events.NewDomain(name, 1, events.WorkCommentPayload{EntityUUID: id, TaskUUID: task, MentionedUserIDs: people})
		if err != nil {
			t.Fatal(err)
		}
		in, err := notifyInput(ctx, fakeLookup{}, l, ev.WithActor(author))
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	for _, name := range []string{events.WorkCommentCreated, events.WorkCommentUpdated} {
		in := run(lookup, name, comment, author, 7, 8, 9)
		if in == nil || in.Event != "work.task.mentioned" || !slices.Equal(in.UserIDs, []int64{7, 8}) || in.Vars["preview"] != "bakar mısın?" || in.Vars["title"] != "Giriş" || in.Vars["actor"] == "" {
			t.Fatalf("%s -> %+v", name, in)
		}
	}
	if in := run(lookup, events.WorkCommentCreated, comment); in != nil {
		t.Fatalf("without mentions -> %+v", in)
	}
	if in := run(lookup, events.WorkCommentCreated, comment, author, 9); in != nil {
		t.Fatalf("only the author and a stranger -> %+v", in)
	}
	if in := run(lookup, events.WorkCommentCreated, uuid.New(), 7); in != nil {
		t.Fatalf("a deleted comment -> %+v", in)
	}
	lookup.tasks = map[uuid.UUID]TaskInfo{task: {Title: "Gizli", ProjectName: "P", Private: true}}
	if in := run(lookup, events.WorkCommentCreated, comment, 7); in == nil || in.Vars["private"] != "1" || in.Vars["preview"] != "" || in.Vars["actor"] != "" || in.Vars["project"] != "" {
		t.Fatalf("private project -> %+v", in)
	}
}

// TestWorkDescriptionNotifications: a description tells those it newly mentions,
// beside the person the task is given to (TMS-36).
func TestWorkDescriptionNotifications(t *testing.T) {
	ctx, task, author, assignee := context.Background(), uuid.New(), int64(3), int64(7)
	lookup := fakeTaskLookup{
		tasks:   map[uuid.UUID]TaskInfo{task: {Title: "Giriş", ProjectName: "Çekirdek", AssigneeUserID: &assignee}},
		canView: map[int64]bool{author: true, 7: true, 8: true},
	}
	run := func(name string, changed []string, people ...int64) (first, mentioned *notifusecase.NotifyInput) {
		t.Helper()
		ev, err := events.NewDomain(name, 1, events.WorkPayload{EntityUUID: task, ChangedFields: changed, MentionedUserIDs: people})
		if err != nil {
			t.Fatal(err)
		}
		ev = ev.WithActor(author)
		if first, err = notifyInput(ctx, fakeLookup{}, lookup, ev); err != nil {
			t.Fatal(err)
		}
		if mentioned, err = notifyDescriptionInput(ctx, fakeLookup{}, lookup, ev, first); err != nil {
			t.Fatal(err)
		}
		if mentioned != nil && mentioned.DedupeKey == ev.EventID.String() {
			t.Fatal("the two notifications of an event need their own keys")
		}
		return first, mentioned
	}
	first, in := run(events.WorkTaskCreated, nil, author, 7, 8, 9)
	if first == nil || first.Event != "work.task.assigned" || in == nil || in.Event != "work.task.mentioned" || !slices.Equal(in.UserIDs, []int64{8}) {
		t.Fatalf("created -> %+v, %+v", first, in)
	}
	first, in = run(events.WorkTaskUpdated, []string{"description", "mentions"}, 7, 8)
	if first != nil || in == nil || !slices.Equal(in.UserIDs, []int64{7, 8}) || in.Vars["title"] != "Giriş" {
		t.Fatalf("updated -> %+v, %+v", first, in)
	}
	if _, in = run(events.WorkTaskUpdated, []string{"description"}); in != nil {
		t.Fatalf("without mentions -> %+v", in)
	}
}

func TestWorkTaskNotifications(t *testing.T) {
	ctx := context.Background()
	taskID := uuid.MustParse("11111111-2222-3333-4444-555555555555")
	unknownID := uuid.MustParse("99999999-9999-9999-9999-999999999999")
	assignee := int64(7)
	actor := int64(3)

	makeEvent := func(name string, id uuid.UUID, actorID *int64, changed ...string) events.Event {
		ev, err := events.NewDomain(name, 1, events.WorkPayload{
			EntityUUID:    id,
			ChangedFields: changed,
		})
		if err != nil {
			t.Fatalf("NewDomain: %v", err)
		}
		ev.ActorUserID = actorID
		return ev
	}

	cases := []struct {
		name       string
		lookup     TaskLookup
		ev         events.Event
		wantEvent  string
		wantUserID int64
		wantVars   map[string]string
		wantNil    bool
	}{
		{
			name: "created with assignee notifies assigned",
			lookup: fakeTaskLookup{tasks: map[uuid.UUID]TaskInfo{
				taskID: {Title: "API hatasını düzelt", ProjectName: "Çekirdek", Status: "todo", AssigneeUserID: &assignee},
			}},
			ev:         makeEvent(events.WorkTaskCreated, taskID, &actor),
			wantEvent:  "work.task.assigned",
			wantUserID: assignee,
			wantVars:   map[string]string{"title": "API hatasını düzelt", "project": "Çekirdek", "status": "todo", "actor": "Ali Veli", "url": workTaskURL(taskID)},
		},
		{
			name: "updated with assignee notifies assigned",
			lookup: fakeTaskLookup{tasks: map[uuid.UUID]TaskInfo{
				taskID: {Title: "API hatasını düzelt", ProjectName: "Çekirdek", Status: "in_progress", AssigneeUserID: &assignee},
			}},
			ev:         makeEvent(events.WorkTaskUpdated, taskID, &actor, "assignee", "status"),
			wantEvent:  "work.task.assigned",
			wantUserID: assignee,
			wantVars:   map[string]string{"title": "API hatasını düzelt", "project": "Çekirdek", "status": "in_progress", "actor": "Ali Veli", "url": workTaskURL(taskID)},
		},
		{
			name: "updated with status only notifies status_changed",
			lookup: fakeTaskLookup{tasks: map[uuid.UUID]TaskInfo{
				taskID: {Title: "API hatasını düzelt", ProjectName: "Çekirdek", Status: "done", AssigneeUserID: &assignee},
			}},
			ev:         makeEvent(events.WorkTaskUpdated, taskID, &actor, "status"),
			wantEvent:  "work.task.status_changed",
			wantUserID: assignee,
			wantVars:   map[string]string{"title": "API hatasını düzelt", "project": "Çekirdek", "status": "done", "actor": "Ali Veli", "url": workTaskURL(taskID)},
		},
		{
			name: "actor excluded",
			lookup: fakeTaskLookup{tasks: map[uuid.UUID]TaskInfo{
				taskID: {Title: "API hatasını düzelt", AssigneeUserID: &actor},
			}},
			ev:      makeEvent(events.WorkTaskCreated, taskID, &actor),
			wantNil: true,
		},
		{
			name: "user without view access excluded",
			lookup: fakeTaskLookup{
				tasks: map[uuid.UUID]TaskInfo{
					taskID: {Title: "API hatasını düzelt", AssigneeUserID: &assignee},
				},
				canView: map[int64]bool{assignee: false},
			},
			ev:      makeEvent(events.WorkTaskUpdated, taskID, &actor, "status"),
			wantNil: true,
		},
		{
			name: "private project carries only title",
			lookup: fakeTaskLookup{tasks: map[uuid.UUID]TaskInfo{
				taskID: {Title: "Gizli görev", ProjectName: "Gizli Proje", Status: "in_progress", AssigneeUserID: &assignee, Private: true},
			}},
			ev:         makeEvent(events.WorkTaskUpdated, taskID, &actor, "status"),
			wantEvent:  "work.task.status_changed",
			wantUserID: assignee,
			wantVars:   map[string]string{"title": "Gizli görev", "private": "1", "url": workTaskURL(taskID)},
		},
		{
			name:    "nil lookup notifies nobody",
			lookup:  nil,
			ev:      makeEvent(events.WorkTaskCreated, taskID, &actor),
			wantNil: true,
		},
		{
			name: "unknown task notifies nobody",
			lookup: fakeTaskLookup{tasks: map[uuid.UUID]TaskInfo{
				taskID: {Title: "API hatasını düzelt", AssigneeUserID: &assignee},
			}},
			ev:      makeEvent(events.WorkTaskCreated, unknownID, &actor),
			wantNil: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in, err := notifyInput(ctx, fakeLookup{}, tc.lookup, tc.ev)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.wantNil {
				if in != nil {
					t.Fatalf("expected nil input, got %+v", in)
				}
				return
			}
			if in == nil {
				t.Fatal("expected non-nil input")
			}
			if in.Event != tc.wantEvent {
				t.Fatalf("event = %q, want %q", in.Event, tc.wantEvent)
			}
			if len(in.UserIDs) != 1 || in.UserIDs[0] != tc.wantUserID {
				t.Fatalf("UserIDs = %v, want [%d]", in.UserIDs, tc.wantUserID)
			}
			if want := "/work/tasks/" + taskID.String(); in.ActionURL != want {
				t.Fatalf("ActionURL = %q, want %q", in.ActionURL, want)
			}
			if len(in.Vars) != len(tc.wantVars) {
				t.Fatalf("Vars = %v, want %v", in.Vars, tc.wantVars)
			}
			for k, want := range tc.wantVars {
				if in.Vars[k] != want {
					t.Fatalf("Vars[%q] = %q, want %q", k, in.Vars[k], want)
				}
			}
		})
	}
}

func (fakeLookup) AccessReview(context.Context, int64, uuid.UUID) (AccessReviewInfo, error) {
	return AccessReviewInfo{Period: "2027-01-01", DueAt: time.Date(2027, 1, 15, 4, 0, 0, 0, time.UTC), Timezone: "Europe/Istanbul", ReviewerIDs: []int64{3, 4}}, nil
}

func (fakeLookup) ChatReview(_ context.Context, _ int64, id uuid.UUID) (ChatReviewInfo, error) {
	info := ChatReviewInfo{
		Status: "pending", UserID: 3, UserName: "Mert Demir", ChannelName: "Destek", Timezone: "Europe/Istanbul",
		ExpiresAt: time.Date(2027, 1, 15, 4, 0, 0, 0, time.UTC), ReviewerIDs: []int64{3, 4, 5},
	}
	switch id {
	case uuid.Max:
		info.Status = "cancelled"
	case uuid.Nil:
		info = ChatReviewInfo{} // the project is private now
	}
	return info, nil
}

// The others with the permission hear of a request, whoever asked hears of the
// decision (TMS-64).
func TestChatReviewNotice(t *testing.T) {
	notice := func(event string, id uuid.UUID) *notifusecase.NotifyInput {
		t.Helper()
		ev, err := events.NewDomain(event, 1, events.WorkPayload{EntityUUID: id})
		if err != nil {
			t.Fatal(err)
		}
		in, err := notifyInput(context.Background(), fakeLookup{}, nil, ev)
		if err != nil {
			t.Fatal(err)
		}
		return in
	}
	for event, want := range map[string]struct {
		people []int64
		url    string
	}{
		events.WorkChatReviewCreated:  {[]int64{4, 5}, workApprovalsURL},
		events.WorkChatReviewApproved: {[]int64{3}, workRequestsURL},
		events.WorkChatReviewRejected: {[]int64{3}, workRequestsURL},
	} {
		in := notice(event, uuid.New())
		if in == nil || !slices.Equal(in.UserIDs, want.people) || in.ActionURL != want.url {
			t.Fatalf("%s = %+v", event, in)
		}
		for _, lang := range []string{"tr", "en"} {
			m, ok := content.Build(event, lang, in.Vars, time.Now())
			if !ok || !strings.Contains(m.Title, "Destek") || len(m.Actions) != 1 || m.Push.Body == "" || strings.Contains(m.Push.Title+m.Push.Body, "Destek") {
				t.Errorf("%s %s: message = %+v", event, lang, m)
			}
			if (event == events.WorkChatReviewApproved) != (len(m.Details) == 1) {
				t.Errorf("%s %s: details = %+v", event, lang, m.Details)
			}
		}
		if !slices.Contains(EventConsumer(nil, fakeLookup{}, nil).Events, event) {
			t.Errorf("the consumer does not listen to %s", event)
		}
	}
	if in := notice(events.WorkChatReviewCreated, uuid.Max); in != nil {
		t.Errorf("taken back: %+v", in)
	}
	if in := notice(events.WorkChatReviewApproved, uuid.Nil); in != nil {
		t.Errorf("private project: %+v", in)
	}
}

// Two reviews of one quarter share the dedupe key, so a person who does both
// hears of it once (TMS-88).
func TestAccessReviewNotice(t *testing.T) {
	keys := map[string]bool{}
	for range 2 {
		ev, err := events.NewDomain(events.WorkAccessReviewCreated, 1, events.WorkPayload{EntityUUID: uuid.New()})
		if err != nil {
			t.Fatal(err)
		}
		in, err := notifyInput(context.Background(), fakeLookup{}, nil, ev)
		if err != nil || in == nil || !slices.Equal(in.UserIDs, []int64{3, 4}) || in.ActionURL != workApprovalsURL {
			t.Fatalf("input = %+v, %v", in, err)
		}
		keys[in.DedupeKey] = true
		for _, lang := range []string{"tr", "en"} {
			m, ok := content.Build(in.Event, lang, in.Vars, time.Now())
			if !ok || len(m.Details) != 1 || !strings.Contains(m.Details[0].Value, "15") || len(m.Actions) != 1 || m.Push.Body == "" {
				t.Errorf("%s: message = %+v", lang, m)
			}
		}
	}
	if len(keys) != 1 || keys[""] {
		t.Errorf("dedupe keys = %v", keys)
	}
	if !slices.Contains(EventConsumer(nil, fakeLookup{}, nil).Events, events.WorkAccessReviewCreated) {
		t.Error("the consumer does not listen")
	}
}
