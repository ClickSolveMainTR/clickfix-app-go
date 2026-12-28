package search

import (
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine"
	searchadapters "github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/searchengine/adapters"
	"github.com/google/uuid"
)

// previewLength caps the line shown under a message (runes).
const previewLength = 140

// NoteLabel names the owner of a note, the only person who finds it.
func NoteLabel(userID int64) string { return "user:" + strconv.FormatInt(userID, 10) }

// DepartmentWikiLabel names the readers of the wiki of a department.
func DepartmentWikiLabel(departmentID int64) string {
	return "wiki:department:" + strconv.FormatInt(departmentID, 10)
}

// ChannelLabel names the readers of a channel.
func ChannelLabel(channel uuid.UUID) string { return "channel:" + channel.String() }

// projectLabels answers ObjectLabels once per project of a page of rows.
func (x *Index) projectLabels() func(ctx context.Context, orgID, project int64) ([]string, error) {
	known := map[int64][]string{}
	return func(ctx context.Context, orgID, project int64) ([]string, error) {
		if labels, ok := known[project]; ok {
			return labels, nil
		}
		labels, err := x.labels.ObjectLabels(ctx, orgID, authz.Object{Type: authz.TypeProject, ID: project})
		if err == nil {
			known[project] = labels
		}
		return labels, err
	}
}

// requests is projects for the requests of projects: the number, the subject
// and the customer of the conversation. Its messages are in the messages index
// of the inbox.
func (x *Index) requests(ctx context.Context, p page) ([]searchengine.Document, int64, error) {
	rows, err := x.q.SearchWorkRequestDocs(ctx, db.SearchWorkRequestDocsParams{
		AfterID: p.after, Uuid: p.id, ProjectUuid: p.project, RowLimit: rowLimit(p),
	})
	if err != nil {
		return nil, 0, err
	}
	docs, last, labels := make([]searchengine.Document, 0, len(rows)), p.after, x.projectLabels()
	for _, r := range rows {
		visible, err := labels(ctx, r.OrganizationID, r.ProjectID)
		if err != nil {
			return nil, 0, err
		}
		number := "#" + strconv.FormatInt(r.Number, 10)
		name := strings.TrimSpace(r.Subject)
		if name == "" {
			name = r.ContactName
		}
		docs, last = append(docs, searchengine.Document{
			ID: r.Uuid.String(), Spec: SpecRequests, Title: number + " · " + name, Subtitle: r.ContactName + " · " + r.ProjectName,
			Keywords: []string{number, strconv.FormatInt(r.Number, 10)}, Href: "/inbox?status=all&c=" + r.Uuid.String(),
			Icon: "inbox", OrganizationID: r.OrganizationID, Labels: visible,
		}), r.ID
	}
	return docs, last, nil
}

func (x *Index) wikiPages(ctx context.Context, p page) ([]searchengine.Document, int64, error) {
	return x.pageDocs(ctx, p, false)
}

func (x *Index) notes(ctx context.Context, p page) ([]searchengine.Document, int64, error) {
	return x.pageDocs(ctx, p, true)
}

// pageDocs returns personal notes or the pages of department and project wikis.
func (x *Index) pageDocs(ctx context.Context, p page, personal bool) ([]searchengine.Document, int64, error) {
	rows, err := x.q.SearchWorkPageDocs(ctx, db.SearchWorkPageDocsParams{
		MaxContent: searchadapters.MaxIndexedContent, Personal: personal, AfterID: p.after,
		Uuids: p.uuids, ProjectUuid: p.project, RowLimit: rowLimit(p),
	})
	if err != nil {
		return nil, 0, err
	}
	docs, last, labels := make([]searchengine.Document, 0, len(rows)), p.after, x.projectLabels()
	for _, r := range rows {
		doc := searchengine.Document{
			ID: r.Uuid.String(), Spec: SpecPages, Title: r.Title, Subtitle: r.SpaceName, Body: r.Body,
			Icon: "book", OrganizationID: r.OrganizationID,
		}
		switch {
		case r.OwnerUserID.Valid:
			doc.Spec, doc.Icon = SpecNotes, "note"
			doc.Href, doc.Labels = "/work/pages?page="+doc.ID, []string{NoteLabel(r.OwnerUserID.Int64)}
		case r.DepartmentID.Valid:
			doc.Href = "/work/pages?department=" + uuid.UUID(r.DepartmentUuid.Bytes).String() + "&page=" + doc.ID
			doc.Labels = []string{DepartmentWikiLabel(r.DepartmentID.Int64)}
		default:
			doc.Href = "/work/projects/" + uuid.UUID(r.ProjectUuid.Bytes).String() + "?tab=wiki&page=" + doc.ID
			if doc.Labels, err = labels(ctx, r.OrganizationID, r.ProjectID.Int64); err != nil {
				return nil, 0, err
			}
		}
		docs, last = append(docs, doc), r.ID
	}
	return docs, last, nil
}

// messages returns the messages of work management channels. Who reads a
// channel is decided when somebody searches, so nothing is written again when
// people join or leave.
func (x *Index) messages(ctx context.Context, p page) ([]searchengine.Document, int64, error) {
	rows, err := x.q.SearchWorkMessageDocs(ctx, db.SearchWorkMessageDocsParams{
		MaxContent: searchadapters.MaxIndexedContent, AfterID: p.after, Uuid: p.id, RowLimit: rowLimit(p),
	})
	if err != nil {
		return nil, 0, err
	}
	docs, last := make([]searchengine.Document, 0, len(rows)), p.after
	for _, r := range rows {
		preview := strings.Join(strings.Fields(r.Body), " ")
		if utf8.RuneCountInString(preview) > previewLength {
			preview = string([]rune(preview)[:previewLength-1]) + "…"
		}
		docs, last = append(docs, searchengine.Document{
			ID: r.Uuid.String(), Spec: SpecMessages, Title: r.ChannelName, Subtitle: preview, Body: r.Body,
			Href: "/work/channels?channel=" + r.ChannelUuid.String(), Icon: "message",
			OrganizationID: r.OrganizationID, Labels: []string{ChannelLabel(r.ChannelUuid)},
		}), r.ID
	}
	return docs, last, nil
}
