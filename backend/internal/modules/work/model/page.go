package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Notes and wiki pages (TMS-38).
const (
	PageResource = "work.page"

	PagePersonal   = "personal"
	PageDepartment = "department"
	PageProject    = "project"
)

// Page errors.
var (
	// ErrPageNotFound is a page or a wiki that is not there or that the caller
	// may not see.
	ErrPageNotFound = errors.New("page not found")
	// ErrPageForbidden: the caller may read the wiki but not change it.
	ErrPageForbidden = errors.New("not allowed to change this wiki")
	// ErrPageChanged: the page is not the version the caller has seen.
	ErrPageChanged = errors.New("the page was changed meanwhile; load it again")
)

// PageSpace names where pages stand: the caller's own notes, or the wiki of a
// department or project.
type PageSpace struct {
	Scope string
	UUID  *uuid.UUID
}

// PageDepartmentRef is a department whose wiki the caller reads.
type PageDepartmentRef struct {
	UUID uuid.UUID `json:"uuid"`
	Name string    `json:"name"`
}

// PageNode is a page in the tree. In the trash it stands for everything that
// was deleted with it: PageCount pages.
type PageNode struct {
	UUID       uuid.UUID  `json:"uuid"`
	ParentUUID *uuid.UUID `json:"parent_uuid"`
	Title      string     `json:"title"`
	UpdatedAt  time.Time  `json:"updated_at"`
	DeletedAt  *time.Time `json:"deleted_at"`
	PageCount  int        `json:"page_count"`
}

// PageList is the tree of one space as a flat list, by title.
type PageList struct {
	Items   []PageNode `json:"items"`
	CanEdit bool       `json:"can_edit"`
}

// Page is one page with its text.
type Page struct {
	UUID       uuid.UUID          `json:"uuid"`
	ParentUUID *uuid.UUID         `json:"parent_uuid"`
	Scope      string             `json:"scope"`
	Department *PageDepartmentRef `json:"department"`
	Project    *ProjectRef        `json:"project"`
	Title      string             `json:"title"`
	// Body is Markdown.
	Body      string    `json:"body"`
	Version   int64     `json:"version"`
	UpdatedBy *UserRef  `json:"updated_by"`
	UpdatedAt time.Time `json:"updated_at"`
	CreatedAt time.Time `json:"created_at"`
	CanEdit   bool      `json:"can_edit"`
}

// PageVersion is one saved text in the history of a page.
type PageVersion struct {
	Version int64  `json:"version"`
	Title   string `json:"title"`
	// RestoredFrom is the version this one brought back.
	RestoredFrom *int64    `json:"restored_from"`
	SavedBy      *UserRef  `json:"saved_by"`
	CreatedAt    time.Time `json:"created_at"`
}

// PageVersionDetail is a version with its text.
type PageVersionDetail struct {
	PageVersion
	Body string `json:"body"`
}

// PageInput creates a page.
type PageInput struct {
	Scope          string     `json:"scope"`
	DepartmentUUID *uuid.UUID `json:"department_uuid"`
	ProjectUUID    *uuid.UUID `json:"project_uuid"`
	ParentUUID     *uuid.UUID `json:"parent_uuid"`
	Title          string     `json:"title"`
	Body           string     `json:"body"`
}

// PagePatch changes the text of a page or moves it in its tree; fields left out
// stay. Version is what the caller has seen and required with Title and Body.
type PagePatch struct {
	Version    *int64              `json:"version"`
	Title      *string             `json:"title"`
	Body       *string             `json:"body"`
	ParentUUID Optional[uuid.UUID] `json:"parent_uuid"`
}
