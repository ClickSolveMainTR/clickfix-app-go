package departments_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/departments/model"
	kbmodel "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/model"
	kbrepo "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/repository"
	kbusecase "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/knowledge/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/deptscope"
)

// MCF-12: the customer waits for the department only when a customer answer
// can differ in it. Drafts and internal articles never reach a customer.
func TestDepartmentShapesTheReply(t *testing.T) {
	f := setup(t)
	kb := kbusecase.New(kbrepo.New(f.pool))
	shapes := func(d model.Department) bool {
		t.Helper()
		list, err := f.svc.Candidates(f.ctx, f.org.ID, pgtype.UUID{})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			if c.UUID == d.UUID {
				return c.ShapesReply
			}
		}
		t.Fatal("department is no candidate")
		return false
	}
	article := func(slug, visibility string, dept int64, publish bool) int64 {
		t.Helper()
		id := uuid.New()
		a, err := kb.SaveArticle(f.ctx, f.org.ID, f.users["owner"].ID, uuid.New(), kbmodel.ArticleInput{Slug: slug, Locale: "tr", Title: slug, Body: "Bilgi.", Visibility: visibility,
			Department: deptscope.Optional{Set: true, Value: &id}, DepartmentID: pgtype.Int8{Int64: dept, Valid: true}}, true)
		if err != nil {
			t.Fatal(err)
		}
		if publish {
			if err := kb.Publish(f.ctx, f.org.ID, a.Uuid, a.Version, true); err != nil {
				t.Fatal(err)
			}
		}
		return a.ID
	}
	want := func(step string, sales, support bool) {
		t.Helper()
		if got := [2]bool{shapes(f.sales), shapes(f.support)}; got != [2]bool{sales, support} {
			t.Fatalf("%s: sales, support = %v", step, got)
		}
	}
	want("plain departments", false, false)
	article("taslak", "public", f.sales.ID, false)
	article("ic-not", "internal", f.sales.ID, true)
	want("draft and internal articles", false, false)
	public := article("satis", "public", f.sales.ID, true)
	want("published public article", true, false)
	if _, err := f.pool.Exec(f.ctx, "INSERT INTO department_knowledge_shares(organization_id,department_id,resource_kind,resource_id) VALUES($1,$2,'article',$3)", f.org.ID, f.support.ID, public); err != nil {
		t.Fatal(err)
	}
	want("article shared with support", true, true)
	if _, err := f.pool.Exec(f.ctx, "UPDATE knowledge_articles SET deleted_at=now() WHERE id=$1", public); err != nil {
		t.Fatal(err)
	}
	want("deleted article", false, false)
	text := "Seri numarasını sor."
	if _, err := f.svc.Update(f.ctx, f.org.ID, f.support.UUID, model.Input{AI: &model.AIInput{Instructions: &text}}); err != nil {
		t.Fatal(err)
	}
	off := false
	if _, err := f.svc.Update(f.ctx, f.org.ID, f.sales.UUID, model.Input{AI: &model.AIInput{Enabled: &off}}); err != nil {
		t.Fatal(err)
	}
	want("own instructions, AI off", true, true)
}

// MCF-12: the only department needs no model call, unless its AI is off.
func TestOnlyDepartmentNeedsNoModel(t *testing.T) {
	f := setup(t)
	cls := &classifier{}
	f.svc.Classifier, f.svc.Conversations = cls, &inbox{}
	if _, err := f.pool.Exec(f.ctx, "DELETE FROM departments WHERE id=$1", f.support.ID); err != nil {
		t.Fatal(err)
	}
	c1, u1 := f.conversation(t, 1)
	p, err := f.svc.Route(f.ctx, f.org.ID, c1, "fiyat", "tr")
	if err != nil || p == nil || !p.ByRule || cls.calls != 0 {
		t.Fatalf("route = %+v %v, %d model calls", p, err, cls.calls)
	}
	got, err := f.svc.Conversation(f.ctx, f.org.ID, u1)
	if err != nil || got.Department == nil || got.Department.UUID != f.sales.UUID || *got.Source != model.SourceRule || got.Confidence != nil || len(got.Transfers) != 1 {
		t.Fatalf("conversation = %+v %v", got, err)
	}
	// Its AI is off: taking it unasked would leave every customer without AI.
	off := false
	if _, err := f.svc.Update(f.ctx, f.org.ID, f.sales.UUID, model.Input{AI: &model.AIInput{Enabled: &off}}); err != nil {
		t.Fatal(err)
	}
	c2, u2 := f.conversation(t, 2)
	if _, err := f.svc.Route(f.ctx, f.org.ID, c2, "merhaba", "tr"); err != nil || cls.calls != 1 {
		t.Fatalf("%v, %d model calls", err, cls.calls)
	}
	if got, _ = f.svc.Conversation(f.ctx, f.org.ID, u2); got.Department != nil {
		t.Fatalf("conversation = %+v", got)
	}
}
