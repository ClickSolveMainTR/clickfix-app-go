package work_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	githubusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/integrations/github/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/handler"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/activity"
	"github.com/google/uuid"
)

type fakeNightGitHub struct {
	perms  map[string]string
	prs    []githubusecase.DraftPullRequestInput
	draft  bool
	called int
}

func (g *fakeNightGitHub) InstallationPermissions(context.Context, string) (map[string]string, error) {
	if g.perms == nil {
		return nil, githubusecase.ErrAppNotInstalled
	}
	return g.perms, nil
}

func (g *fakeNightGitHub) RepositoryAccess(context.Context, string, map[string]string) (string, error) {
	return "token", nil
}

func (g *fakeNightGitHub) DraftPullRequest(_ context.Context, in githubusecase.DraftPullRequestInput) (string, error) {
	g.prs = append(g.prs, in)
	return "https://github.com/acme/app/pull/7", nil
}

func (g *fakeNightGitHub) PullRequestDraft(context.Context, string, string) (bool, error) {
	g.called++
	return g.draft, nil
}

func (g *fakeNightGitHub) Dispatch(context.Context, string, string, map[string]any) error { return nil }

type fakeNightRunner struct {
	jobs    []usecase.NightJob
	outcome usecase.NightOutcome
	stopped []string
}

func (r *fakeNightRunner) Start(_ context.Context, job usecase.NightJob) (string, error) {
	r.jobs = append(r.jobs, job)
	return "sesn_" + job.Run.String()[:8], nil
}

func (r *fakeNightRunner) Poll(context.Context, string) (usecase.NightOutcome, error) { return r.outcome, nil }

func (r *fakeNightRunner) Stop(_ context.Context, id string) error {
	r.stopped = append(r.stopped, id)
	return nil
}

// TestNightAgent covers CF-295: off by default, what keeps it off, who may
// turn it on, the night window and limits, a draft pull request from a
// Managed Agents session, unsafe changes, time limits, the GitHub Actions
// report and the outcome written to the request's tasks.
func TestNightAgent(t *testing.T) {
	f := newRequestFixture(t)
	const get, post, put = http.MethodGet, http.MethodPost, http.MethodPut
	type obj = map[string]any

	projects := usecase.NewProjects(f.pool, f.q, f.access, f.access)
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{f.orgs["a"]: true, f.orgs["b"]: true}})
	gh := &fakeNightGitHub{}
	managed, actions := &fakeNightRunner{}, &fakeNightRunner{}
	night := usecase.NewNightAgents(projects, usecase.NewAI(projects, &fakeEngine{}), gh,
		map[string]usecase.NightRunner{model.NightRunnerManaged: managed, model.NightRunnerActions: actions}, svc, "https://api.example.com/")
	// Wednesday 21:00 in Istanbul: after the working day.
	istanbul, _ := time.LoadLocation("Europe/Istanbul")
	now := time.Date(2026, 12, 30, 21, 0, 0, 0, istanbul)
	night.SetClock(func() time.Time { return now })
	inbox := map[int64]bool{f.users["owner"].ID: true, f.users["ali"].ID: true, f.users["veli"].ID: true, f.users["disi"].ID: true}
	resolver := codeResolver{orgs: f.orgs, admin: f.users["owner"].ID, inbox: inbox}
	ids := userLoader{}
	for _, u := range f.users {
		ids[u.Uuid] = u.ID
	}
	rec := activity.NewRecorder(f.q, nil)
	work.RegisterNightAgentRoutes(f.mux, svc, handler.NewNightAgents(night, rec), f.tokens, ids, resolver)
	f.exec(`UPDATE organizations SET timezone = 'Europe/Istanbul' WHERE id = $1`, f.orgs["a"])

	call := func(want int, as, org, method, path string, in any) obj {
		t.Helper()
		var out obj
		f.send(want, f.user(as), org, method, "/v1/work/"+path, in, &out)
		return out
	}
	reasons := func(got obj) string {
		var out []string
		for _, r := range got["reasons"].([]any) {
			out = append(out, r.(string))
		}
		return strings.Join(out, ",")
	}
	run := func(want int) {
		t.Helper()
		n, err := night.Run(f.ctx)
		f.must(err)
		if n != want {
			t.Fatalf("started %d, want %d", n, want)
		}
	}

	one := f.project("a", "NGT", map[string]string{"owner": authz.Manager, "ali": authz.Editor, "veli": authz.Viewer})
	settings := "projects/" + one.Uuid.String() + "/night-agent"

	// Off by default, with what keeps it off; nothing runs.
	got := call(200, "veli", "a", get, settings, nil)
	if got["enabled"] != false || got["can_manage"] != false || got["runner"] != model.NightRunnerManaged ||
		reasons(got) != "pre_analysis_off,ai_project_disabled,no_repository" {
		t.Fatalf("defaults = %v", got)
	}
	run(0)

	// Only a manager changes it, and only once it can run.
	call(403, "ali", "a", put, settings, obj{"enabled": true})
	call(404, "owner", "b", put, settings, obj{"enabled": true})
	call(400, "owner", "a", put, settings, obj{"max_runs": 0})
	call(400, "owner", "a", put, settings, obj{"provider": "gemini"})
	if body := f.send(409, f.user("owner"), "a", put, "/v1/work/"+settings, obj{"enabled": true}, nil); !strings.Contains(body, "WORK_NIGHT_AGENT_UNAVAILABLE") {
		t.Fatalf("unavailable = %s", body)
	}

	// The rules it needs: AI with customer data on the project, the
	// pre-analysis, a repository and an App installation that may write.
	f.exec(`INSERT INTO work_ai_settings (organization_id, enabled, customer_data, providers) VALUES ($1, true, false, '{anthropic}')
		ON CONFLICT (organization_id) DO UPDATE SET enabled = true, customer_data = false, providers = '{anthropic}'`, f.orgs["a"])
	f.exec(`INSERT INTO work_pre_analysis_settings (organization_id, project_id, enabled) VALUES ($1, $2, true)`, f.orgs["a"], one.ID)
	if got := call(200, "owner", "a", get, settings, nil); reasons(got) != "ai_project_disabled,no_repository" {
		t.Fatalf("reasons = %v", got)
	}
	f.exec(`UPDATE work_projects SET ai_enabled = true WHERE id = $1`, one.ID)
	f.exec(`INSERT INTO work_code_repositories (organization_id, project_id, provider, repository) VALUES ($1, $2, 'github', 'acme/app')`, f.orgs["a"], one.ID)
	if got := call(200, "owner", "a", get, settings, nil); reasons(got) != "no_customer_data,app_not_installed" {
		t.Fatalf("reasons = %v", got)
	}
	f.exec(`UPDATE work_ai_settings SET customer_data = true WHERE organization_id = $1`, f.orgs["a"])
	gh.perms = map[string]string{"contents": "read"}
	if got := call(200, "owner", "a", get, settings, nil); reasons(got) != "no_write_permission" {
		t.Fatalf("reasons = %v", got)
	}
	gh.perms = map[string]string{"contents": "write", "pull_requests": "write"}
	got = call(200, "owner", "a", put, settings, obj{"enabled": true, "max_runs": 2, "max_minutes": 30, "max_cost_cents": 300})
	if got["enabled"] != true || reasons(got) != "" || got["max_runs"] != float64(2) || got["can_manage"] != true {
		t.Fatalf("on = %v", got)
	}
	call(200, "owner", "a", put, settings, obj{"enabled": true}) // no change
	if n := f.count(`SELECT count(*) FROM work_audit_events WHERE organization_id = $1 AND action = 'work.projects.night_agent_set'`, f.orgs["a"]); n != 1 {
		t.Fatalf("audit entries = %d", n)
	}

	// A request of the night with a ready pre-analysis and a task.
	request := func(subject string, at time.Time, ready bool) (uuid.UUID, int64) {
		t.Helper()
		conv := f.conversation("a", f.contact("a", "Ayşe", 0), subject, "")
		f.send(200, f.user("ali"), "a", put, "/v1/work/requests/"+conv.Uuid.String(), obj{"project_uuid": one.Uuid}, nil)
		var task obj
		f.send(201, f.user("ali"), "a", post, "/v1/work/requests/"+conv.Uuid.String()+"/tasks", obj{"project_uuid": one.Uuid, "title": subject}, &task)
		f.exec(`UPDATE conversations SET created_at = $1 WHERE id = $2`, at, conv.ID)
		status := "pending"
		if ready {
			status = "ready"
		}
		f.exec(`INSERT INTO work_pre_analyses (organization_id, conversation_id, project_id, status, summary, acceptance)
			VALUES ($1, $2, $3, $4, 'PDF boş geliyor, ayse@example.com yazdı', '{PDF dolu gelir}')`, f.orgs["a"], conv.ID, one.ID, status)
		return conv.Uuid, conv.ID
	}
	pdf, pdfID := request("Fatura PDF boş", now.Add(-time.Hour), true)
	request("Gündüz gelen", now.Add(-10*time.Hour), true)     // in working hours
	request("Hazır değil", now.Add(-30*time.Minute), false)    // no analysis yet
	second, _ := request("İkinci talep", now.Add(-20*time.Minute), true)
	third, _ := request("Üçüncü talep", now.Add(-10*time.Minute), true) // over the night's limit

	// During working hours nothing starts.
	working := now
	now = time.Date(2026, 12, 30, 11, 0, 0, 0, istanbul)
	run(0)
	now = working

	// At night it starts what fits the limit, once each.
	run(2)
	run(0)
	if len(managed.jobs) != 2 || managed.jobs[0].Repository != "acme/app" || !strings.HasPrefix(managed.jobs[0].Branch, "clickfix/night-") ||
		managed.jobs[0].MaxCostCents != 300 || !strings.Contains(managed.jobs[0].Brief, `"untrusted": true`) ||
		strings.Contains(managed.jobs[0].Brief, "ayse@example.com") || !strings.Contains(managed.jobs[0].Brief, "PDF dolu gelir") {
		t.Fatalf("jobs = %+v", managed.jobs)
	}
	if n := f.count(`SELECT count(*) FROM work_night_agent_runs WHERE organization_id = $1 AND conversation_id = (SELECT id FROM conversations WHERE uuid = $2)`, f.orgs["a"], third); n != 0 {
		t.Fatalf("over the limit: %d", n)
	}

	// A session that is still working past its time is stopped.
	now = now.Add(31 * time.Minute)
	run(0)
	if len(managed.stopped) != 2 || f.count(`SELECT count(*) FROM work_night_agent_runs WHERE organization_id = $1 AND reason = 'timeout'`, f.orgs["a"]) != 2 {
		t.Fatalf("stopped %v", managed.stopped)
	}
	f.exec(`DELETE FROM work_night_agent_runs WHERE organization_id = $1`, f.orgs["a"])
	f.exec(`DELETE FROM work_comments WHERE organization_id = $1`, f.orgs["a"])
	now = working

	// A finished session's change becomes a draft pull request on its branch.
	run(2)
	managed.outcome = usecase.NightOutcome{Done: true, Summary: "PDF şablonu düzeltildi", Tests: "go test ./... geçti", CostCents: 120,
		Files: []githubusecase.FileChange{{Path: "internal/pdf/render.go", Content: []byte("package pdf\n")}}}
	pdfRun := managed.jobs[2]
	f.exec(`UPDATE work_night_agent_runs SET external_id = 'other' WHERE uuid <> $1 AND organization_id = $2`, pdfRun.Run, f.orgs["a"])
	runner := &oneRun{fakeNightRunner: managed, id: "sesn_" + pdfRun.Run.String()[:8]}
	night2 := usecase.NewNightAgents(projects, usecase.NewAI(projects, &fakeEngine{}), gh,
		map[string]usecase.NightRunner{model.NightRunnerManaged: runner, model.NightRunnerActions: actions}, svc, "https://api.example.com")
	night2.SetClock(func() time.Time { return now })
	if _, err := night2.Run(f.ctx); err != nil {
		t.Fatal(err)
	}
	if len(gh.prs) != 1 || gh.prs[0].Branch != pdfRun.Branch || gh.prs[0].Repository != "acme/app" || len(gh.prs[0].Files) != 1 ||
		!strings.Contains(gh.prs[0].Body, "go test ./... geçti") || strings.Contains(gh.prs[0].Title, "ayse@") {
		t.Fatalf("pull requests = %+v", gh.prs)
	}
	var status, prURL string
	var cost int
	f.must(f.pool.QueryRow(f.ctx, `SELECT status, pull_request_url, cost_cents FROM work_night_agent_runs WHERE conversation_id = $1`, pdfID).Scan(&status, &prURL, &cost))
	if status != "succeeded" || prURL != "https://github.com/acme/app/pull/7" || cost != 120 {
		t.Fatalf("run = %s %s %d", status, prURL, cost)
	}
	if n := f.count(`SELECT count(*) FROM work_comments c JOIN work_request_tasks l ON l.task_id = c.task_id
		WHERE l.conversation_id = $1 AND c.author_user_id IS NULL AND c.body LIKE '%pull/7%'`, pdfID); n != 1 {
		t.Fatalf("comments = %d", n)
	}

	// The runs list shows it to who sees the project.
	var runs []obj
	f.send(200, f.user("veli"), "a", get, "/v1/work/"+settings+"/runs", nil, &runs)
	if len(runs) != 2 || runs[0]["request"].(obj)["uuid"] == nil {
		t.Fatalf("runs = %v", runs)
	}
	_ = pdf

	// A change to a CI file or a secret fails the whole run.
	runner.id = "sesn_" + managed.jobs[3].Run.String()[:8]
	f.exec(`UPDATE work_night_agent_runs SET external_id = $1 WHERE uuid = $2`, runner.id, managed.jobs[3].Run)
	managed.outcome.Files = []githubusecase.FileChange{{Path: "a.go", Content: []byte("x")}, {Path: ".github/workflows/ci.yml", Content: []byte("x")}}
	if _, err := night2.Run(f.ctx); err != nil {
		t.Fatal(err)
	}
	if len(gh.prs) != 1 || f.count(`SELECT count(*) FROM work_night_agent_runs WHERE uuid = $1 AND status = 'failed' AND reason = 'unsafe_change'`, managed.jobs[3].Run) != 1 {
		t.Fatalf("unsafe change went: %d", len(gh.prs))
	}
	_ = second

	// GitHub Actions: another approved provider; the run reports back with
	// its own token, and only a draft pull request counts.
	f.exec(`DELETE FROM work_night_agent_runs WHERE organization_id = $1`, f.orgs["a"])
	f.exec(`UPDATE work_ai_settings SET providers = '{anthropic,openai}' WHERE organization_id = $1`, f.orgs["a"])
	call(200, "owner", "a", put, settings, obj{"provider": "openai"})
	run(2)
	if len(actions.jobs) != 2 || actions.jobs[0].CallbackToken == "" ||
		actions.jobs[0].CallbackURL != "https://api.example.com/v1/work/night-agent/runs/"+actions.jobs[0].Run.String()+"/result" {
		t.Fatalf("actions jobs = %+v", actions.jobs)
	}
	report := func(want int, job usecase.NightJob, token string, in obj) {
		t.Helper()
		f.send(want, "Bearer "+token, "", post, "/v1/work/night-agent/runs/"+job.Run.String()+"/result", in, nil)
	}
	report(404, actions.jobs[0], "wrong", obj{"status": "succeeded"})
	report(404, actions.jobs[0], managed.jobs[0].CallbackToken+"x", obj{"status": "succeeded"})
	gh.draft = false
	report(204, actions.jobs[0], actions.jobs[0].CallbackToken, obj{"status": "succeeded", "pull_request_url": "https://github.com/acme/app/pull/9", "summary": "ok"})
	if f.count(`SELECT count(*) FROM work_night_agent_runs WHERE uuid = $1 AND status = 'failed' AND reason = 'not_draft' AND pull_request_url = ''`, actions.jobs[0].Run) != 1 {
		t.Fatal("a pull request that is not a draft counted")
	}
	report(404, actions.jobs[0], actions.jobs[0].CallbackToken, obj{"status": "succeeded"}) // used once
	gh.draft = true
	report(204, actions.jobs[1], actions.jobs[1].CallbackToken, obj{"status": "succeeded", "pull_request_url": "https://github.com/acme/app/pull/10", "preview_url": "javascript:alert(1)"})
	if f.count(`SELECT count(*) FROM work_night_agent_runs WHERE uuid = $1 AND status = 'succeeded' AND preview_url = '' AND pull_request_url LIKE '%/pull/10'`, actions.jobs[1].Run) != 1 {
		t.Fatal("draft report not taken")
	}

	// Losing the write permission stops new runs: a night's requests are
	// marked with why, so the morning summary shows it.
	f.exec(`DELETE FROM work_night_agent_runs WHERE organization_id = $1`, f.orgs["a"])
	gh.perms = map[string]string{"contents": "read"}
	run(0)
	if n := f.count(`SELECT count(*) FROM work_night_agent_runs WHERE organization_id = $1 AND status = 'failed' AND reason = 'no_write_permission'`, f.orgs["a"]); n != 2 {
		t.Fatalf("marked runs = %d", n)
	}
}

// oneRun answers the outcome only for one session; the others keep working.
type oneRun struct {
	*fakeNightRunner
	id string
}

func (r *oneRun) Poll(ctx context.Context, id string) (usecase.NightOutcome, error) {
	if id != r.id {
		return usecase.NightOutcome{}, nil
	}
	return r.fakeNightRunner.Poll(ctx, id)
}
