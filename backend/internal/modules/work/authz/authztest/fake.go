// Package authztest has an in-memory authz for tests. Never wire it into the
// server.
package authztest

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
)

// grants lists the stored relations that satisfy an asked relation.
var grants = map[string][]string{
	authz.CanView:   {authz.Viewer, authz.Editor, authz.Manager},
	authz.CanEdit:   {authz.Editor, authz.Manager},
	authz.CanManage: {authz.Manager},
	// Custom roles are not known here.
	authz.CanEditSettings:  {authz.Manager},
	authz.CanManageMembers: {authz.Manager},
}

// Fake is an authz.Checker and authz.Writer that knows only direct user
// tuples; team and department subjects are refused. The owner department of a
// project (authz.Parent) is accepted but gives nothing: roles are not
// inherited here. Writes ignore q, so they do not roll back with the caller's
// transaction.
type Fake struct {
	mu     sync.Mutex
	tuples map[int64]map[authz.Tuple]authz.Window
}

var (
	_ authz.Checker = (*Fake)(nil)
	_ authz.Writer  = (*Fake)(nil)
)

// New returns a Fake that denies everything until tuples are written.
func New() *Fake { return &Fake{tuples: map[int64]map[authz.Tuple]authz.Window{}} }

// Check implements authz.Checker.
func (f *Fake) Check(ctx context.Context, orgID int64, subject authz.Subject, relation string, object authz.Object) (bool, error) {
	ids, err := f.ListObjects(ctx, orgID, subject, relation, object.Type)
	return slices.Contains(ids, object.ID), err
}

// ListObjects implements authz.Checker.
func (f *Fake) ListObjects(_ context.Context, orgID int64, subject authz.Subject, relation, objectType string) ([]int64, error) {
	now := time.Now()
	return f.list(orgID, subject, relation, objectType, func(w authz.Window) bool {
		return w.Permanent() || (!w.StartsAt.After(now) && w.ExpiresAt.After(now))
	})
}

// CheckUntil implements authz.Checker.
func (f *Fake) CheckUntil(_ context.Context, orgID int64, subject authz.Subject, relation string, object authz.Object, until time.Time) (bool, error) {
	now := time.Now()
	ids, err := f.list(orgID, subject, relation, object.Type, func(w authz.Window) bool {
		return w.Permanent() || (!until.IsZero() && !w.StartsAt.After(now) && w.ExpiresAt.After(now) && !w.ExpiresAt.Before(until))
	})
	return slices.Contains(ids, object.ID), err
}

func (f *Fake) list(orgID int64, subject authz.Subject, relation, objectType string, counts func(authz.Window) bool) ([]int64, error) {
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
	for t, w := range f.tuples[orgID] {
		if counts(w) && t.Object.Type == objectType && t.Subject == subject && slices.Contains(stored, t.Relation) {
			ids = append(ids, t.Object.ID)
		}
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

// Write implements authz.Writer. An invalid tuple changes nothing.
func (f *Fake) Write(_ context.Context, _ *db.Queries, orgID int64, add, remove []authz.Tuple) error {
	if err := valid(slices.Concat(add, remove)); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range remove {
		delete(f.tuples[orgID], t)
	}
	for _, t := range add {
		f.set(orgID, t, authz.Window{})
	}
	return nil
}

// Grant implements authz.Writer.
func (f *Fake) Grant(_ context.Context, _ *db.Queries, orgID int64, t authz.Tuple, w authz.Window) (bool, error) {
	if t.Relation == authz.Parent {
		return false, fmt.Errorf("%w: %s is not a role", authz.ErrInvalid, t.Relation)
	}
	if err := valid([]authz.Tuple{t}); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if old, ok := f.tuples[orgID][t]; ok && old.Permanent() {
		return false, nil
	}
	f.set(orgID, t, w)
	return true, nil
}

// set stores a tuple; the caller holds the lock.
func (f *Fake) set(orgID int64, t authz.Tuple, w authz.Window) {
	if f.tuples[orgID] == nil {
		f.tuples[orgID] = map[authz.Tuple]authz.Window{}
	}
	f.tuples[orgID][t] = w
}

// valid refuses the tuples Fake does not know.
func valid(tuples []authz.Tuple) error {
	for _, t := range tuples {
		owner := t.Object.Type == authz.TypeProject && t.Relation == authz.Parent && t.Subject == authz.Subject{Type: authz.TypeDepartment, ID: t.Subject.ID}
		if !owner && (!slices.Contains(grants[authz.CanView], t.Relation) || t.Subject != authz.User(t.Subject.ID)) {
			return fmt.Errorf("%w: cannot store %+v", authz.ErrInvalid, t)
		}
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
