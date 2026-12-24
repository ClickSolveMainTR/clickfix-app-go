package content

import (
	"strings"
	"testing"
)

func TestWorkTaskBuilders(t *testing.T) {
	cases := []struct {
		name       string
		event      string
		lang       string
		vars       Vars
		wantTitle  string
		wantLead   string
		wantPush   Push
		wantDetail string
		wantQuote  string
	}{
		{
			name:       "assigned tr",
			event:      "work.task.assigned",
			lang:       "tr",
			vars:       Vars{"title": "Raporu hazırla", "actor": "Ali Veli", "project": "Pazarlama", "status": "todo", "url": "/work"},
			wantTitle:  "Görev size atandı · Raporu hazırla",
			wantLead:   "Ali Veli, “Raporu hazırla” görevini size atadı.",
			wantPush:   Push{Title: "Görev size atandı", Body: "Size bir görev atandı."},
			wantDetail: "Pazarlama",
		},
		{
			name:       "assigned en",
			event:      "work.task.assigned",
			lang:       "en",
			vars:       Vars{"title": "Prepare report", "actor": "Ali Veli", "project": "Marketing", "status": "todo", "url": "/work"},
			wantTitle:  "Task assigned to you · Prepare report",
			wantLead:   "Ali Veli assigned task “Prepare report” to you.",
			wantPush:   Push{Title: "Task assigned", Body: "A task was assigned to you."},
			wantDetail: "Marketing",
		},
		{
			name:      "mentioned tr",
			event:     "work.task.mentioned",
			lang:      "tr",
			vars:      Vars{"title": "Raporu hazırla", "actor": "Ali Veli", "preview": "Buna bakar mısın?", "url": "/work"},
			wantTitle: "Bir görevde sizden bahsedildi · Raporu hazırla",
			wantLead:  "Ali Veli, “Raporu hazırla” görevinde sizden bahsetti.",
			wantPush:  Push{Title: "Sizden bahsedildi", Body: "Bir görevde sizden bahsedildi."},
			wantQuote: "Buna bakar mısın?",
		},
		{
			name:      "mentioned en",
			event:     "work.task.mentioned",
			lang:      "en",
			vars:      Vars{"title": "Prepare report", "actor": "Ali Veli", "preview": "Can you check this?", "url": "/work"},
			wantTitle: "You were mentioned on a task · Prepare report",
			wantLead:  "Ali Veli mentioned you on task “Prepare report”.",
			wantPush:  Push{Title: "You were mentioned", Body: "You were mentioned on a task."},
			wantQuote: "Can you check this?",
		},
		{
			name:       "status changed tr",
			event:      "work.task.status_changed",
			lang:       "tr",
			vars:       Vars{"title": "Raporu hazırla", "actor": "Ali Veli", "status": "done", "project": "Pazarlama", "url": "/work"},
			wantTitle:  "Görev durumu güncellendi · Raporu hazırla",
			wantLead:   "Ali Veli, “Raporu hazırla” görevinin durumunu done olarak güncelledi.",
			wantPush:   Push{Title: "Görev durumu güncellendi", Body: "Atandığınız bir görevin durumu değişti."},
			wantDetail: "done",
		},
		{
			name:       "status changed en",
			event:      "work.task.status_changed",
			lang:       "en",
			vars:       Vars{"title": "Prepare report", "actor": "Ali Veli", "status": "done", "project": "Marketing", "url": "/work"},
			wantTitle:  "Task status updated · Prepare report",
			wantLead:   "Ali Veli updated the status of task “Prepare report” to done.",
			wantPush:   Push{Title: "Task status updated", Body: "A task assigned to you changed status."},
			wantDetail: "done",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, ok := Build(tc.event, tc.lang, tc.vars, now)
			if !ok {
				t.Fatalf("missing builder for %s", tc.event)
			}
			if m.Title != tc.wantTitle {
				t.Fatalf("Title = %q, want %q", m.Title, tc.wantTitle)
			}
			if m.Lead != tc.wantLead {
				t.Fatalf("Lead = %q, want %q", m.Lead, tc.wantLead)
			}
			if m.Push != tc.wantPush {
				t.Fatalf("Push = %+v, want %+v", m.Push, tc.wantPush)
			}
			if m.Quote != tc.wantQuote {
				t.Fatalf("Quote = %q, want %q", m.Quote, tc.wantQuote)
			}
			if tc.wantDetail != "" {
				found := false
				for _, d := range m.Details {
					if d.Value == tc.wantDetail {
						found = true
					}
				}
				if !found {
					t.Fatalf("Details %+v missing %q", m.Details, tc.wantDetail)
				}
			}
			a, ok := m.Primary()
			if !ok || a.URL != "/work" {
				t.Fatalf("Primary = %+v, %v", a, ok)
			}
		})
	}
}

func TestWorkTaskPrivateProjectCarriesOnlyTitle(t *testing.T) {
	secrets := []string{"GizliProje", "Ali Veli", "gizli yorum", "in_progress"}
	vars := Vars{
		"private": "1",
		"title":   "Müşteri geçişi",
		"project": "GizliProje",
		"actor":   "Ali Veli",
		"preview": "gizli yorum",
		"status":  "in_progress",
		"url":     "/work",
	}
	for _, event := range []string{"work.task.assigned", "work.task.mentioned", "work.task.status_changed"} {
		for _, lang := range []string{"tr", "en"} {
			t.Run(event+"/"+lang, func(t *testing.T) {
				m, ok := Build(event, lang, vars, now)
				if !ok {
					t.Fatalf("missing builder for %s", event)
				}
				if !strings.Contains(m.Title, "Müşteri geçişi") {
					t.Fatalf("Title missing task title: %q", m.Title)
				}
				if !strings.Contains(m.Lead, "Müşteri geçişi") {
					t.Fatalf("Lead missing task title: %q", m.Lead)
				}
				if len(m.Details) != 0 {
					t.Fatalf("private task must have no details, got %+v", m.Details)
				}
				if m.Quote != "" {
					t.Fatalf("private task must have no quote, got %q", m.Quote)
				}
				if strings.Contains(m.Push.Title+m.Push.Body, "Müşteri geçişi") {
					t.Fatalf("push must not carry task title: %+v", m.Push)
				}
				all := strings.Join([]string{m.Title, m.Lead, m.Summary(), m.EmailText("https://app.example.test"), m.Push.Title, m.Push.Body}, "\n")
				for _, s := range secrets {
					if strings.Contains(all, s) {
						t.Fatalf("private task leaked %q in:\n%s", s, all)
					}
				}
			})
		}
	}
}
