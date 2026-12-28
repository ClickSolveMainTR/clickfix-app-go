// Package search keeps the records of work management in the search index
// (TMS-76, TMS-77): projects, tasks, requests, wiki pages, notes and channel
// messages. Every document carries labels that name who may see it; the filter
// of a query is made of the labels of the person (usecase.SearchAccess).
package search

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/safeconv"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	searchadapters "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine/adapters"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// Spec ids of the indexes.
const (
	SpecProjects = "work_projects"
	SpecTasks    = "work_tasks"
	SpecRequests = "work_requests"
	SpecPages    = "work_pages"
	SpecNotes    = "work_notes"
	SpecMessages = "work_messages"
)

// Specs are the indexes of work management.
func Specs() []string {
	return []string{SpecProjects, SpecTasks, SpecRequests, SpecPages, SpecNotes, SpecMessages}
}

// Queries is what the index reads. *db.Queries satisfies it.
type Queries interface {
	SearchWorkProjectDocs(ctx context.Context, arg db.SearchWorkProjectDocsParams) ([]db.SearchWorkProjectDocsRow, error)
	SearchWorkTaskDocs(ctx context.Context, arg db.SearchWorkTaskDocsParams) ([]db.SearchWorkTaskDocsRow, error)
	SearchWorkRequestDocs(ctx context.Context, arg db.SearchWorkRequestDocsParams) ([]db.SearchWorkRequestDocsRow, error)
	SearchWorkPageDocs(ctx context.Context, arg db.SearchWorkPageDocsParams) ([]db.SearchWorkPageDocsRow, error)
	SearchWorkMessageDocs(ctx context.Context, arg db.SearchWorkMessageDocsParams) ([]db.SearchWorkMessageDocsRow, error)
	ListWorkPageBranch(ctx context.Context, arg db.ListWorkPageBranchParams) ([]uuid.UUID, error)
}

// Labels answers who may see a project. *authz.Service satisfies it.
type Labels interface {
	ObjectLabels(ctx context.Context, orgID int64, object authz.Object) ([]string, error)
	SubjectLabels(ctx context.Context, orgID int64, subject authz.Subject) ([]string, error)
}

// Index builds the documents and follows the events.
type Index struct {
	q      Queries
	labels Labels
	// Indexer writes for the event consumer. It is built from a registry that
	// holds Adapters, so it is set afterwards.
	Indexer *searchengine.Indexer
}

// New builds the index.
func New(q Queries, labels Labels) *Index { return &Index{q: q, labels: labels} }

// Enabled reports whether events are written to the index.
func (x *Index) Enabled() bool { return x != nil && x.Indexer.Enabled() }

// Adapters returns the adapters for the search registry.
func (x *Index) Adapters() []searchengine.Adapter {
	return []searchengine.Adapter{
		adapter{spec(searchengine.Spec{ID: SpecProjects, LabelKey: "search.specs_work_projects", Icon: "folder"}), x.projects},
		adapter{spec(searchengine.Spec{ID: SpecTasks, LabelKey: "search.specs_work_tasks", Icon: "check"}), x.tasks},
		adapter{spec(searchengine.Spec{ID: SpecRequests, LabelKey: "search.specs_work_requests", Icon: "inbox"}), x.requests},
		adapter{spec(searchengine.Spec{ID: SpecPages, LabelKey: "search.specs_work_pages", Icon: "book"}), x.wikiPages},
		adapter{spec(searchengine.Spec{ID: SpecNotes, LabelKey: "search.specs_work_notes", Icon: "note"}), x.notes},
		// The title of a message is its channel: searching it would list every
		// message of the channel.
		adapter{spec(searchengine.Spec{ID: SpecMessages, LabelKey: "search.specs_work_messages", Icon: "message", Searchable: []string{"body"}}), x.messages},
	}
}

// spec fills in what the indexes share.
func spec(s searchengine.Spec) searchengine.Spec {
	s.Permission = rbac.PermTenantWorkAccess
	if s.Searchable == nil {
		s.Searchable = []string{"title", "keywords", "subtitle", "body"}
	}
	s.Tenant, s.Labeled = true, true
	return s
}

// page is a part of a table in id order, or the records named by id, uuids or
// project.
type page struct {
	after   int64
	limit   int
	id      pgtype.UUID
	uuids   []uuid.UUID // wiki pages and notes
	project pgtype.UUID // tasks, requests and wiki pages of one project
}

// projects returns a page of documents and the id of its last row.
func (x *Index) projects(ctx context.Context, p page) ([]searchengine.Document, int64, error) {
	rows, err := x.q.SearchWorkProjectDocs(ctx, db.SearchWorkProjectDocsParams{
		MaxContent: searchadapters.MaxIndexedContent, AfterID: p.after, Uuid: p.id, RowLimit: rowLimit(p),
	})
	if err != nil {
		return nil, 0, err
	}
	docs, last := make([]searchengine.Document, 0, len(rows)), p.after
	for _, r := range rows {
		labels, err := x.labels.ObjectLabels(ctx, r.OrganizationID, authz.Object{Type: authz.TypeProject, ID: r.ID})
		if err != nil {
			return nil, 0, err
		}
		docs, last = append(docs, searchengine.Document{
			ID: r.Uuid.String(), Spec: SpecProjects, Title: r.Name, Subtitle: r.Key, Body: r.Description,
			Href: "/work/projects/" + r.Uuid.String(), Icon: "folder", OrganizationID: r.OrganizationID, Labels: labels,
		}), r.ID
	}
	return docs, last, nil
}

// tasks is projects for tasks.
func (x *Index) tasks(ctx context.Context, p page) ([]searchengine.Document, int64, error) {
	rows, err := x.q.SearchWorkTaskDocs(ctx, db.SearchWorkTaskDocsParams{
		MaxContent: searchadapters.MaxIndexedContent, AfterID: p.after, Uuid: p.id, ProjectUuid: p.project, RowLimit: rowLimit(p),
	})
	if err != nil {
		return nil, 0, err
	}
	docs, last := make([]searchengine.Document, 0, len(rows)), p.after
	byProject := map[int64][]string{}
	for _, r := range rows {
		labels, ok := byProject[r.ProjectID]
		if !ok {
			if labels, err = x.labels.ObjectLabels(ctx, r.OrganizationID, authz.Object{Type: authz.TypeProject, ID: r.ProjectID}); err != nil {
				return nil, 0, err
			}
			byProject[r.ProjectID] = labels
		}
		code := r.ProjectKey + "-" + strconv.FormatInt(int64(r.Number), 10)
		docs, last = append(docs, searchengine.Document{
			ID: r.Uuid.String(), Spec: SpecTasks, Title: code + " · " + r.Title, Subtitle: r.ProjectName, Keywords: []string{code}, Body: r.Description,
			Href: "/work/tasks/" + r.Uuid.String(), Icon: "check", OrganizationID: r.OrganizationID, Labels: labels,
		}), r.ID
	}
	return docs, last, nil
}

// adapter serves one kind of record to the search engine.
type adapter struct {
	spec  searchengine.Spec
	fetch func(ctx context.Context, p page) ([]searchengine.Document, int64, error)
}

var _ searchengine.BatchLister = adapter{}

func (a adapter) Spec() searchengine.Spec { return a.spec }

func (a adapter) ListAll(ctx context.Context) ([]searchengine.Document, error) {
	var out []searchengine.Document
	err := a.ListBatches(ctx, batch, func(docs []searchengine.Document) error {
		out = append(out, docs...)
		return nil
	})
	return out, err
}

func (a adapter) ListBatches(ctx context.Context, size int, fn func([]searchengine.Document) error) error {
	for after := int64(0); ; {
		docs, last, err := a.fetch(ctx, page{after: after, limit: size})
		if err != nil {
			return err
		}
		if len(docs) > 0 {
			if err := fn(docs); err != nil {
				return err
			}
		}
		if len(docs) < size {
			return nil
		}
		after = last
	}
}

func (a adapter) Document(ctx context.Context, id string) (searchengine.Document, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(id))
	if err != nil {
		return searchengine.Document{}, fmt.Errorf("%s search: invalid uuid: %w", a.spec.ID, searchengine.ErrNotFound)
	}
	docs, _, err := a.fetch(ctx, one(parsed))
	if err != nil {
		return searchengine.Document{}, err
	}
	if len(docs) == 0 {
		return searchengine.Document{}, fmt.Errorf("%s search: %w", a.spec.ID, searchengine.ErrNotFound)
	}
	return docs[0], nil
}

func one(id uuid.UUID) page { return page{limit: 1, id: key(id), uuids: []uuid.UUID{id}} }

func key(id uuid.UUID) pgtype.UUID { return pgtype.UUID{Bytes: id, Valid: true} }

func rowLimit(p page) int32 { return safeconv.ToInt32(p.limit) }
