package demoseed

import (
	"context"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
)

// demoPages are notes and wiki pages (TMS-38), parents first. A page belongs
// to a project, to a department or, without both, to its author. texts are its
// versions, oldest first.
var demoPages = []struct {
	project, department, parent, title, author string
	texts                                      []string
}{
	{project: "MP", title: "Portal rehberi", author: "elif.kara", texts: []string{
		"Müşteri Portalı ile ilgili bildiklerimiz burada.",
		"Müşteri Portalı ile ilgili bildiklerimiz burada.\n\n- **Yayın günü:** salı\n- **Test ortamı:** her gece sıfırlanır\n\nYeni bir şey öğrenince alt sayfa açın.",
	}},
	{project: "MP", parent: "Portal rehberi", title: "Yayın adımları", author: "burak.sahin", texts: []string{
		"1. Test ortamında dene\n2. Sürüm notunu yaz\n3. Yayına al",
		"1. Test ortamında dene\n2. Sürüm notunu yaz\n3. Destek ekibine haber ver\n4. Yayına al\n5. İlk saat hataları izle",
	}},
	{project: "MP", parent: "Portal rehberi", title: "Sık yapılan hatalar", author: "elif.kara", texts: []string{
		"## Fatura PDF'i açılmıyor\n\nÖnce müşterinin tarayıcısını sorun, sonra faturanın tarihine bakın.",
	}},
	{department: "Destek", title: "Nöbet düzeni", author: "elif.kara", texts: []string{
		"Hafta içi nöbet 09.00 - 18.00 arasıdır. Devir notu gün sonunda yazılır.",
	}},
	{title: "Haftalık notlarım", author: "elif.kara", texts: []string{
		"- Yayın adımlarını ekiple gözden geçir\n- Nöbet listesini güncelle",
	}},
}

func (s *seeder) seedPages(ctx context.Context) error {
	rows, record := map[string]db.WorkPage{}, []audit.Entry{}
	for _, p := range demoPages {
		author, scope := i8(s.users[p.author].ID), ""
		in := db.CreateWorkPageParams{OrganizationID: s.org.ID, ParentID: i8(rows[p.parent].ID), Title: p.title, Body: p.texts[0], CreatedBy: author}
		switch {
		case p.project != "":
			in.ProjectID, scope = i8(s.projects[p.project].ID), model.PageProject
		case p.department != "":
			in.DepartmentID, scope = i8(s.departments[p.department].ID), model.PageDepartment
		default:
			in.OwnerUserID = author
		}
		row, err := s.q.CreateWorkPage(ctx, in)
		if err != nil {
			return err
		}
		rows[p.title] = row
		for i, text := range p.texts {
			if i > 0 {
				if err := s.q.SaveWorkPageText(ctx, db.SaveWorkPageTextParams{OrganizationID: s.org.ID, ID: row.ID, Title: p.title, Body: text}); err != nil {
					return err
				}
			}
			if err := s.q.AddWorkPageVersion(ctx, db.AddWorkPageVersionParams{OrganizationID: s.org.ID, PageID: row.ID, SavedBy: author}); err != nil {
				return err
			}
		}
		if scope != "" { // notes leave no record
			record = append(record, audit.Entry{
				Actor: audit.User(author.Int64), Action: model.PageResource + ".created", Resource: model.PageResource,
				ResourceUUID: row.Uuid, Payload: map[string]any{"scope": scope},
			})
		}
	}
	return audit.Append(ctx, s.q, s.org.ID, record...)
}
