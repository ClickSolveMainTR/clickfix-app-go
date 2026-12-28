package usecase

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	worksearch "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/search"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/events"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/outbox"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	maxPageTitle = 200
	maxPageBody  = 100000
	// maxPageDepth is how many pages may stand below one another.
	maxPageDepth = 8
	maxPages     = 1000 // of one space, without its trash
)

// Pages is the use case of notes and wiki pages (TMS-38). Notes are their
// owner's alone and leave no event and no audit record. A project wiki follows
// the project. A department wiki is written by the people of the department and
// by who edits there by a role, and read by who sees the department by a role.
type Pages struct {
	projects *Projects
	index    NoteIndex
}

// NoteIndex writes one record into the search index again. *searchengine.Indexer
// satisfies it.
type NoteIndex interface {
	EnqueueUpsert(ctx context.Context, spec, id string)
}

// WithNoteIndex keeps personal notes in the search index (TMS-77). Notes leave
// no event, so this is the only thing that tells the index.
func (s *Pages) WithNoteIndex(index NoteIndex) *Pages {
	s.index = index
	return s
}

// indexNote writes a note and everything below it again: they go to the trash
// and come back together. Like the other indexes of the platform it fails soft;
// the hits are checked before they are shown.
func (s *Pages) indexNote(ctx context.Context, org int64, sp pageSpace, id uuid.UUID) {
	if s.index == nil || !sp.owner.Valid {
		return
	}
	ids, err := s.q().ListWorkPageBranch(ctx, db.ListWorkPageBranchParams{OrganizationID: org, Uuid: id})
	if err != nil {
		slog.WarnContext(ctx, "work_note_index_failed", "page", id, "error", err)
		return
	}
	for _, note := range ids {
		s.index.EnqueueUpsert(ctx, worksearch.SpecNotes, note.String())
	}
}

// NewPages builds the use case.
func NewPages(projects *Projects) *Pages { return &Pages{projects: projects} }

func (s *Pages) q() *db.Queries { return s.projects.q }

// pageSpace is a space the caller sees. Exactly one of the ids is set.
type pageSpace struct {
	owner, department, project pgtype.Int8

	departmentRef *model.PageDepartmentRef
	projectRef    *model.ProjectRef
	edit          bool
	archived      bool
}

func (sp pageSpace) scope() string {
	switch {
	case sp.project.Valid:
		return model.PageProject
	case sp.department.Valid:
		return model.PageDepartment
	}
	return model.PagePersonal
}

// departments returns the departments whose wiki the user reads.
func (s *Pages) departments(ctx context.Context, org, user int64) ([]db.ListWorkPageDepartmentsRow, error) {
	ids, err := s.projects.check.ListObjects(ctx, org, authz.User(user), authz.CanView, authz.TypeDepartment)
	if err != nil {
		return nil, err
	}
	return s.q().ListWorkPageDepartments(ctx, db.ListWorkPageDepartmentsParams{OrganizationID: org, UserID: user, Ids: ids})
}

// Departments lists the department wikis the user reads.
func (s *Pages) Departments(ctx context.Context, org, user int64) ([]model.PageDepartmentRef, error) {
	rows, err := s.departments(ctx, org, user)
	out := make([]model.PageDepartmentRef, 0, len(rows))
	for _, d := range rows {
		out = append(out, model.PageDepartmentRef{UUID: d.Uuid, Name: d.Name})
	}
	return out, err
}

// departmentSpace is the wiki of the department that match picks.
func (s *Pages) departmentSpace(ctx context.Context, org, user int64, match func(db.ListWorkPageDepartmentsRow) bool) (pageSpace, error) {
	rows, err := s.departments(ctx, org, user)
	if err != nil {
		return pageSpace{}, err
	}
	i := slices.IndexFunc(rows, match)
	if i < 0 {
		return pageSpace{}, model.ErrPageNotFound
	}
	d := rows[i]
	sp := pageSpace{department: int8Of(d.ID), departmentRef: &model.PageDepartmentRef{UUID: d.Uuid, Name: d.Name}, edit: d.IsMember}
	if !sp.edit {
		sp.edit, err = s.projects.check.Check(ctx, org, authz.User(user), authz.CanEdit, authz.Object{Type: authz.TypeDepartment, ID: d.ID})
	}
	return sp, err
}

func (s *Pages) projectSpace(ctx context.Context, org, user int64, p db.WorkProject) (pageSpace, error) {
	sp := pageSpace{project: int8Of(p.ID), projectRef: &model.ProjectRef{UUID: p.Uuid, Key: p.Key, Name: p.Name}, archived: p.ArchivedAt.Valid}
	see, err := s.projects.check.Check(ctx, org, authz.User(user), authz.CanView, object(p.ID))
	if err == nil && !see {
		err = model.ErrPageNotFound
	}
	if err != nil {
		return sp, err
	}
	sp.edit, err = s.projects.check.Check(ctx, org, authz.User(user), authz.CanEdit, object(p.ID))
	return sp, err
}

// space resolves the space a request names.
func (s *Pages) space(ctx context.Context, org, user int64, in model.PageSpace) (pageSpace, error) {
	if in.Scope == model.PagePersonal {
		return pageSpace{owner: int8Of(user), edit: true}, nil
	}
	if in.Scope != model.PageDepartment && in.Scope != model.PageProject {
		return pageSpace{}, invalid("scope", "invalid", "scope is personal, department or project")
	}
	if in.UUID == nil {
		return pageSpace{}, invalid(in.Scope+"_uuid", "required", in.Scope+"_uuid is required")
	}
	if in.Scope == model.PageDepartment {
		return s.departmentSpace(ctx, org, user, func(d db.ListWorkPageDepartmentsRow) bool { return d.Uuid == *in.UUID })
	}
	p, err := s.q().GetWorkProjectByUUID(ctx, db.GetWorkProjectByUUIDParams{OrganizationID: org, Uuid: *in.UUID})
	if errors.Is(err, pgx.ErrNoRows) {
		return pageSpace{}, model.ErrPageNotFound
	}
	if err != nil {
		return pageSpace{}, err
	}
	return s.projectSpace(ctx, org, user, p)
}

// find returns a page the user sees, also one in the trash, and its space.
func (s *Pages) find(ctx context.Context, org, user int64, id uuid.UUID) (db.WorkPage, pageSpace, error) {
	p, err := s.q().GetWorkPage(ctx, db.GetWorkPageParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return p, pageSpace{}, model.ErrPageNotFound
	}
	if err != nil {
		return p, pageSpace{}, err
	}
	switch {
	case p.OwnerUserID.Valid:
		if p.OwnerUserID.Int64 != user {
			return p, pageSpace{}, model.ErrPageNotFound
		}
		return p, pageSpace{owner: p.OwnerUserID, edit: true}, nil
	case p.DepartmentID.Valid:
		sp, err := s.departmentSpace(ctx, org, user, func(d db.ListWorkPageDepartmentsRow) bool { return d.ID == p.DepartmentID.Int64 })
		return p, sp, err
	}
	project, err := s.q().GetWorkProjectByID(ctx, db.GetWorkProjectByIDParams{OrganizationID: org, ID: p.ProjectID.Int64})
	if err != nil {
		return p, pageSpace{}, err
	}
	sp, err := s.projectSpace(ctx, org, user, project)
	return p, sp, err
}

// open is find without the trash.
func (s *Pages) open(ctx context.Context, org, user int64, id uuid.UUID) (db.WorkPage, pageSpace, error) {
	p, sp, err := s.find(ctx, org, user, id)
	if err == nil && p.DeletedAt.Valid {
		err = model.ErrPageNotFound
	}
	return p, sp, err
}

func (sp pageSpace) writable() error {
	switch {
	case !sp.edit:
		return model.ErrPageForbidden
	case sp.archived:
		return model.ErrArchived
	}
	return nil
}

// editable returns a page whose text the user may change now.
func (s *Pages) editable(ctx context.Context, org, user int64, id uuid.UUID) (db.WorkPage, pageSpace, error) {
	p, sp, err := s.open(ctx, org, user, id)
	if err == nil {
		err = sp.writable()
	}
	return p, sp, err
}

func listPages(ctx context.Context, q *db.Queries, org int64, sp pageSpace, deleted bool) ([]db.ListWorkPagesRow, error) {
	return q.ListWorkPages(ctx, db.ListWorkPagesParams{
		OrganizationID: org, OwnerUserID: sp.owner, DepartmentID: sp.department, ProjectID: sp.project, Deleted: deleted,
	})
}

// List returns the pages of a space or, for who may change them, its trash.
func (s *Pages) List(ctx context.Context, org, user int64, in model.PageSpace, deleted bool) (model.PageList, error) {
	out := model.PageList{Items: []model.PageNode{}}
	sp, err := s.space(ctx, org, user, in)
	if err != nil {
		return out, err
	}
	if deleted && !sp.edit {
		return out, model.ErrPageForbidden
	}
	rows, err := listPages(ctx, s.q(), org, sp, deleted)
	if err != nil {
		return out, err
	}
	out.CanEdit = sp.writable() == nil
	uuids, together := map[int64]uuid.UUID{}, map[int64]int{}
	for _, r := range rows {
		uuids[r.ID] = r.Uuid
		together[r.DeletedWith.Int64]++
	}
	for _, r := range rows {
		node := model.PageNode{UUID: r.Uuid, Title: r.Title, UpdatedAt: r.UpdatedAt.Time, PageCount: 1}
		if deleted {
			if r.DeletedWith.Int64 != r.ID {
				continue
			}
			node.DeletedAt, node.PageCount = &r.DeletedAt.Time, together[r.ID]
		} else if parent, ok := uuids[r.ParentID.Int64]; ok && r.ParentID.Valid {
			node.ParentUUID = &parent
		}
		out.Items = append(out.Items, node)
	}
	return out, nil
}

// Get returns a page.
func (s *Pages) Get(ctx context.Context, org, user int64, id uuid.UUID) (model.Page, error) {
	p, sp, err := s.open(ctx, org, user, id)
	if err != nil {
		return model.Page{}, err
	}
	out := model.Page{
		UUID: p.Uuid, Scope: sp.scope(), Department: sp.departmentRef, Project: sp.projectRef, Title: p.Title, Body: p.Body, Version: p.Version,
		CreatedAt: p.CreatedAt.Time, UpdatedAt: p.UpdatedAt.Time, CanEdit: sp.writable() == nil,
	}
	if p.ParentID.Valid {
		rows, err := listPages(ctx, s.q(), org, sp, false)
		if err != nil {
			return out, err
		}
		if i := slices.IndexFunc(rows, func(r db.ListWorkPagesRow) bool { return r.ID == p.ParentID.Int64 }); i >= 0 {
			out.ParentUUID = &rows[i].Uuid
		}
	}
	v, err := s.q().GetWorkPageVersion(ctx, db.GetWorkPageVersionParams{OrganizationID: org, PageID: p.ID, Version: p.Version})
	if err != nil {
		return out, err
	}
	out.UpdatedBy = savedBy(v.SavedByUuid, v.SavedByName, v.SavedBySurname)
	return out, nil
}

func savedBy(id pgtype.UUID, name, surname pgtype.Text) *model.UserRef {
	if !id.Valid {
		return nil
	}
	return &model.UserRef{UUID: id.Bytes, Name: name.String, Surname: surname.String}
}

// write runs fn in a transaction that holds the pages of the organization, and
// the project of a project wiki open.
func (s *Pages) write(ctx context.Context, org int64, sp pageSpace, fn func(q *db.Queries) error) error {
	return s.projects.withTx(ctx, func(q *db.Queries) error {
		if err := q.LockWorkPages(ctx, org); err != nil {
			return err
		}
		if sp.project.Valid {
			if _, err := lockOpen(ctx, q, org, sp.project.Int64); err != nil {
				return err
			}
		}
		return fn(q)
	})
}

// pageTree is the pages of one space that are not in the trash.
type pageTree map[int64]db.ListWorkPagesRow

func readPageTree(ctx context.Context, q *db.Queries, org int64, sp pageSpace) (pageTree, error) {
	rows, err := listPages(ctx, q, org, sp, false)
	t := make(pageTree, len(rows))
	for _, r := range rows {
		t[r.ID] = r
	}
	return t, err
}

// depth is how many pages stand from the root down to this one, 0 for none.
// The tree has no cycles: place refuses them.
func (t pageTree) depth(id pgtype.Int8) int {
	n := 0
	for p, ok := t[id.Int64]; id.Valid && ok; p, ok = t[id.Int64] {
		n++
		id = p.ParentID
	}
	return n
}

// below returns the page and everything under it, and how many levels that is.
func (t pageTree) below(id int64) ([]int64, int) {
	ids, level, height := []int64{id}, []int64{id}, 0
	for ; len(level) > 0; height++ {
		next := []int64{}
		for _, p := range t {
			if p.ParentID.Valid && slices.Contains(level, p.ParentID.Int64) {
				next = append(next, p.ID)
			}
		}
		ids, level = append(ids, next...), next
	}
	return ids, height
}

// place returns the id of the parent under which a branch of that height may
// stand; page is the root of the branch, 0 for a new page.
func (t pageTree) place(parent *uuid.UUID, page int64, height int) (pgtype.Int8, error) {
	if parent == nil {
		return pgtype.Int8{}, nil
	}
	for id, p := range t {
		if p.Uuid != *parent {
			continue
		}
		if page != 0 {
			if ids, _ := t.below(page); slices.Contains(ids, id) {
				return pgtype.Int8{}, invalid("parent_uuid", "cycle", "a page cannot stand below itself")
			}
		}
		if t.depth(int8Of(id))+height > maxPageDepth {
			return pgtype.Int8{}, invalid("parent_uuid", "too_deep", fmt.Sprintf("pages go at most %d levels deep", maxPageDepth))
		}
		return int8Of(id), nil
	}
	return pgtype.Int8{}, invalid("parent_uuid", "not_found", "no such page in this wiki")
}

func pageTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if n := utf8.RuneCountInString(title); n == 0 || n > maxPageTitle {
		return "", invalid("title", "invalid", fmt.Sprintf("1-%d characters", maxPageTitle))
	}
	return title, nil
}

func checkPageBody(body string) error {
	if utf8.RuneCountInString(body) > maxPageBody {
		return invalid("body", "too_long", fmt.Sprintf("at most %d characters", maxPageBody))
	}
	return nil
}

func tooManyPages() error {
	return invalid("title", "limit", fmt.Sprintf("at most %d pages in one place", maxPages))
}

// Create adds a page to a space.
func (s *Pages) Create(ctx context.Context, org, user int64, in model.PageInput) (model.Page, error) {
	at := model.PageSpace{Scope: in.Scope, UUID: in.DepartmentUUID}
	if in.Scope == model.PageProject {
		at.UUID = in.ProjectUUID
	}
	sp, err := s.space(ctx, org, user, at)
	if err == nil {
		err = sp.writable()
	}
	if err != nil {
		return model.Page{}, err
	}
	title, err := pageTitle(in.Title)
	if err == nil {
		err = checkPageBody(in.Body)
	}
	if err != nil {
		return model.Page{}, err
	}
	var created db.WorkPage
	err = s.write(ctx, org, sp, func(q *db.Queries) error {
		tree, err := readPageTree(ctx, q, org, sp)
		if err != nil {
			return err
		}
		if len(tree) >= maxPages {
			return tooManyPages()
		}
		parent, err := tree.place(in.ParentUUID, 0, 1)
		if err != nil {
			return err
		}
		created, err = q.CreateWorkPage(ctx, db.CreateWorkPageParams{
			OrganizationID: org, OwnerUserID: sp.owner, DepartmentID: sp.department, ProjectID: sp.project,
			ParentID: parent, Title: title, Body: in.Body, CreatedBy: int8Of(user),
		})
		if err != nil {
			return err
		}
		if err := q.AddWorkPageVersion(ctx, db.AddWorkPageVersionParams{OrganizationID: org, PageID: created.ID, SavedBy: int8Of(user)}); err != nil {
			return err
		}
		return recordPage(ctx, q, events.WorkPageCreated, "created", org, user, created, sp, nil, nil)
	})
	if err != nil {
		return model.Page{}, err
	}
	s.indexNote(ctx, org, sp, created.Uuid)
	return s.Get(ctx, org, user, created.Uuid)
}

// current reads the page again inside a transaction.
func currentPage(ctx context.Context, q *db.Queries, org int64, id uuid.UUID) (db.WorkPage, error) {
	p, err := q.GetWorkPage(ctx, db.GetWorkPageParams{OrganizationID: org, Uuid: id})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && p.DeletedAt.Valid {
		err = model.ErrPageNotFound
	}
	return p, err
}

// Update changes the text of a page, which makes a new version, or moves the
// page with everything below it, which does not.
func (s *Pages) Update(ctx context.Context, org, user int64, id uuid.UUID, in model.PagePatch) (model.Page, error) {
	_, sp, err := s.editable(ctx, org, user, id)
	if err != nil {
		return model.Page{}, err
	}
	text := in.Title != nil || in.Body != nil
	if text && in.Version == nil {
		return model.Page{}, invalid("version", "required", "version is required")
	}
	if in.Title != nil {
		title, err := pageTitle(*in.Title)
		if err != nil {
			return model.Page{}, err
		}
		in.Title = &title
	}
	if in.Body != nil {
		if err := checkPageBody(*in.Body); err != nil {
			return model.Page{}, err
		}
	}
	err = s.write(ctx, org, sp, func(q *db.Queries) error {
		p, err := currentPage(ctx, q, org, id)
		if err != nil {
			return err
		}
		if text && p.Version != *in.Version {
			return model.ErrPageChanged
		}
		changed := []string{}
		if in.ParentUUID.Set {
			tree, err := readPageTree(ctx, q, org, sp)
			if err != nil {
				return err
			}
			_, height := tree.below(p.ID)
			parent, err := tree.place(in.ParentUUID.Value, p.ID, height)
			if err != nil {
				return err
			}
			if parent != p.ParentID {
				if err := q.MoveWorkPage(ctx, db.MoveWorkPageParams{OrganizationID: org, ID: p.ID, ParentID: parent}); err != nil {
					return err
				}
				changed = append(changed, "parent")
			}
		}
		title, body := p.Title, p.Body
		if in.Title != nil && *in.Title != title {
			title, changed = *in.Title, append(changed, "title")
		}
		if in.Body != nil && *in.Body != body {
			body, changed = *in.Body, append(changed, "body")
		}
		if title != p.Title || body != p.Body {
			if err := savePageText(ctx, q, p, user, title, body, pgtype.Int8{}); err != nil {
				return err
			}
		}
		if len(changed) == 0 {
			return nil
		}
		return recordPage(ctx, q, events.WorkPageUpdated, "updated", org, user, p, sp, changed, nil)
	})
	if err != nil {
		return model.Page{}, err
	}
	s.indexNote(ctx, org, sp, id)
	return s.Get(ctx, org, user, id)
}

func savePageText(ctx context.Context, q *db.Queries, p db.WorkPage, user int64, title, body string, restoredFrom pgtype.Int8) error {
	if err := q.SaveWorkPageText(ctx, db.SaveWorkPageTextParams{OrganizationID: p.OrganizationID, ID: p.ID, Title: title, Body: body}); err != nil {
		return err
	}
	return q.AddWorkPageVersion(ctx, db.AddWorkPageVersionParams{OrganizationID: p.OrganizationID, PageID: p.ID, SavedBy: int8Of(user), RestoredFrom: restoredFrom})
}

// Delete moves a page and everything below it to the trash.
func (s *Pages) Delete(ctx context.Context, org, user int64, id uuid.UUID) (int, error) {
	_, sp, err := s.editable(ctx, org, user, id)
	if err != nil {
		return 0, err
	}
	n := 0
	err = s.write(ctx, org, sp, func(q *db.Queries) error {
		p, err := currentPage(ctx, q, org, id)
		if err != nil {
			return err
		}
		tree, err := readPageTree(ctx, q, org, sp)
		if err != nil {
			return err
		}
		ids, _ := tree.below(p.ID)
		n = len(ids)
		if err := q.DeleteWorkPages(ctx, db.DeleteWorkPagesParams{OrganizationID: org, Ids: ids, DeletedWith: p.ID}); err != nil {
			return err
		}
		if err := q.DeleteWorkPageDrafts(ctx, db.DeleteWorkPageDraftsParams{OrganizationID: org, PageIds: ids}); err != nil {
			return err
		}
		return recordPage(ctx, q, events.WorkPageDeleted, "deleted", org, user, p, sp, nil, map[string]any{"pages": n})
	})
	if err == nil {
		s.indexNote(ctx, org, sp, id)
	}
	return n, err
}

// Restore brings a page back from the trash with the pages that were deleted
// with it. Where its parent is gone, or it does not fit there any more, it
// comes back at the top.
func (s *Pages) Restore(ctx context.Context, org, user int64, id uuid.UUID) (model.Page, error) {
	_, sp, err := s.find(ctx, org, user, id)
	if err == nil {
		err = sp.writable()
	}
	if err != nil {
		return model.Page{}, err
	}
	err = s.write(ctx, org, sp, func(q *db.Queries) error {
		p, err := q.GetWorkPage(ctx, db.GetWorkPageParams{OrganizationID: org, Uuid: id})
		if errors.Is(err, pgx.ErrNoRows) || err == nil && p.DeletedWith.Int64 != p.ID {
			return model.ErrPageNotFound // not in the trash, or only as a part of another page
		}
		if err != nil {
			return err
		}
		n, err := q.RestoreWorkPages(ctx, db.RestoreWorkPagesParams{OrganizationID: org, DeletedWith: p.ID})
		if err != nil {
			return err
		}
		tree, err := readPageTree(ctx, q, org, sp)
		if err != nil {
			return err
		}
		if len(tree) > maxPages {
			return tooManyPages()
		}
		_, height := tree.below(p.ID)
		above := tree.depth(p.ParentID)
		if p.ParentID.Valid && (above == 0 || above+height > maxPageDepth) {
			if err := q.MoveWorkPage(ctx, db.MoveWorkPageParams{OrganizationID: org, ID: p.ID}); err != nil {
				return err
			}
		}
		return recordPage(ctx, q, events.WorkPageRestored, "restored", org, user, p, sp, nil, map[string]any{"pages": n})
	})
	if err != nil {
		return model.Page{}, err
	}
	s.indexNote(ctx, org, sp, id)
	return s.Get(ctx, org, user, id)
}

// Versions lists the history of a page, newest first.
func (s *Pages) Versions(ctx context.Context, org, user int64, id uuid.UUID, limit, offset int32) ([]model.PageVersion, int64, error) {
	p, _, err := s.open(ctx, org, user, id)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.q().ListWorkPageVersions(ctx, db.ListWorkPageVersionsParams{OrganizationID: org, PageID: p.ID, LimitCount: limit, OffsetCount: offset})
	if err != nil {
		return nil, 0, err
	}
	out := make([]model.PageVersion, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPageVersion(db.GetWorkPageVersionRow{
			Version: r.Version, Title: r.Title, RestoredFrom: r.RestoredFrom, CreatedAt: r.CreatedAt,
			SavedByUuid: r.SavedByUuid, SavedByName: r.SavedByName, SavedBySurname: r.SavedBySurname,
		}))
	}
	total, err := s.q().CountWorkPageVersions(ctx, db.CountWorkPageVersionsParams{OrganizationID: org, PageID: p.ID})
	return out, total, err
}

func toPageVersion(r db.GetWorkPageVersionRow) model.PageVersion {
	out := model.PageVersion{Version: r.Version, Title: r.Title, SavedBy: savedBy(r.SavedByUuid, r.SavedByName, r.SavedBySurname), CreatedAt: r.CreatedAt.Time}
	if r.RestoredFrom.Valid {
		out.RestoredFrom = &r.RestoredFrom.Int64
	}
	return out
}

func getPageVersion(ctx context.Context, q *db.Queries, org, page, version int64) (db.GetWorkPageVersionRow, error) {
	v, err := q.GetWorkPageVersion(ctx, db.GetWorkPageVersionParams{OrganizationID: org, PageID: page, Version: version})
	if errors.Is(err, pgx.ErrNoRows) {
		err = model.ErrPageNotFound
	}
	return v, err
}

// Version returns one version with its text.
func (s *Pages) Version(ctx context.Context, org, user int64, id uuid.UUID, version int64) (model.PageVersionDetail, error) {
	p, _, err := s.open(ctx, org, user, id)
	if err != nil {
		return model.PageVersionDetail{}, err
	}
	v, err := getPageVersion(ctx, s.q(), org, p.ID, version)
	return model.PageVersionDetail{PageVersion: toPageVersion(v), Body: v.Body}, err
}

// RestoreVersion saves the text of an old version as a new one, so the text of
// today stays in the history. seen is the version the caller has seen last.
func (s *Pages) RestoreVersion(ctx context.Context, org, user int64, id uuid.UUID, version int64, seen *int64) (model.Page, error) {
	_, sp, err := s.editable(ctx, org, user, id)
	if err != nil {
		return model.Page{}, err
	}
	if seen == nil {
		return model.Page{}, invalid("version", "required", "version is required")
	}
	err = s.write(ctx, org, sp, func(q *db.Queries) error {
		p, err := currentPage(ctx, q, org, id)
		if err != nil {
			return err
		}
		if p.Version != *seen {
			return model.ErrPageChanged
		}
		v, err := getPageVersion(ctx, q, org, p.ID, version)
		if err != nil {
			return err
		}
		if v.Title == p.Title && v.Body == p.Body {
			return nil
		}
		if err := savePageText(ctx, q, p, user, v.Title, v.Body, int8Of(version)); err != nil {
			return err
		}
		return recordPage(ctx, q, events.WorkPageUpdated, "version_restored", org, user, p, sp, []string{"title", "body"}, map[string]any{"restored_from": version})
	})
	if err != nil {
		return model.Page{}, err
	}
	s.indexNote(ctx, org, sp, id)
	return s.Get(ctx, org, user, id)
}

// recordPage writes the event and the audit record of a wiki page. The title
// is free text and stays out of both. Personal notes are nobody else's
// business and leave neither.
func recordPage(ctx context.Context, q *db.Queries, event, action string, org, user int64, p db.WorkPage, sp pageSpace, changed []string, payload map[string]any) error {
	if sp.owner.Valid {
		return nil
	}
	ev, err := events.NewDomain(event, org, events.WorkPayload{EntityUUID: p.Uuid, ChangedFields: changed})
	if err != nil {
		return err
	}
	if err := outbox.EnqueueQueries(ctx, q, ev.WithEntity("work_page", &p.ID, &p.Uuid).WithActor(user)); err != nil {
		return err
	}
	if payload == nil {
		payload = map[string]any{}
	}
	payload["scope"] = sp.scope()
	if len(changed) > 0 {
		payload["changed_fields"] = changed
	}
	return audit.Append(ctx, q, org, audit.Entry{
		Actor: audit.User(user), Action: model.PageResource + "." + action, Resource: model.PageResource, ResourceUUID: p.Uuid, Payload: payload,
	})
}
