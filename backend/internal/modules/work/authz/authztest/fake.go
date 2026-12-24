// Package authztest has an in-memory authz for tests. Never wire it into the
// server.
package authztest

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
)

// grants lists the stored relations that satisfy an asked relation.
var grants = map[string][]string{
	authz.CanView:   {authz.Viewer, authz.Editor, authz.Manager},
	authz.CanEdit:   {authz.Editor, authz.Manager},
	authz.CanManage: {authz.Manager},
}

// Fake is an authz.Checker and authz.Writer that knows only direct user
// tuples; team and department subjects are refused. The owner department of a
// project (authz.Parent) is accepted but gives nothing: roles are not
// inherited here. Writes ignore q, so they do not roll back with the caller's
// transaction.
type Fake struct {
	mu     sync.Mutex
	tuples map[int64]map[authz.Tuple]bool
}

var (
	_ authz.Checker = (*Fake)(nil)
	_ authz.Writer  = (*Fake)(nil)
)

// New returns a Fake that denies everything until tuples are written.
func New() *Fake { return &Fake{tuples: map[int64]map[authz.Tuple]bool{}} }

// Check implements authz.Checker.
func (f *Fake) Check(ctx context.Context, orgID int64, subject authz.Subject, relation string, object authz.Object) (bool, error) {
	ids, err := f.ListObjects(ctx, orgID, subject, relation, object.Type)
	return slices.Contains(ids, object.ID), err
}

// ListObjects implements authz.Checker.
func (f *Fake) ListObjects(_ context.Context, orgID int64, subject authz.Subject, relation, objectType string) ([]int64, error) {
	if subject != authz.User(subject.ID) {
		return nil, fmt.Errorf("%w: cannot ask about %+v", authz.ErrInvalid, subject)
	}
	stored, ok := grants[relation]
	if !ok {
		return nil, fmt.Errorf("%w: cannot ask for %q", authz.ErrInvalid, relation)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := []int64{}
	for t := range f.tuples[orgID] {
		if t.Object.Type == objectType && t.Subject == subject && slices.Contains(stored, t.Relation) {
			ids = append(ids, t.Object.ID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

// Write implements authz.Writer. An invalid tuple changes nothing.
func (f *Fake) Write(_ context.Context, _ *db.Queries, orgID int64, add, remove []authz.Tuple) error {
	for _, t := range slices.Concat(add, remove) {
		owner := t.Object.Type == authz.TypeProject && t.Relation == authz.Parent && t.Subject == authz.Subject{Type: authz.TypeDepartment, ID: t.Subject.ID}
		if !owner && (!slices.Contains(grants[authz.CanView], t.Relation) || t.Subject != authz.User(t.Subject.ID)) {
			return fmt.Errorf("%w: cannot store %+v", authz.ErrInvalid, t)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tuples[orgID] == nil {
		f.tuples[orgID] = map[authz.Tuple]bool{}
	}
	for _, t := range remove {
		delete(f.tuples[orgID], t)
	}
	for _, t := range add {
		f.tuples[orgID][t] = true
	}
	return nil
}

// DeleteObject implements authz.Writer.
func (f *Fake) DeleteObject(_ context.Context, _ *db.Queries, orgID int64, object authz.Object) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for t := range f.tuples[orgID] {
		if t.Object == object {
			delete(f.tuples[orgID], t)
		}
	}
	return nil
}
