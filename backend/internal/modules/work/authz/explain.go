package authz

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/google/uuid"
)

// Why somebody can view a project (TMS-14).
const (
	// ReasonRole is a stored role on the project or on a scope above it.
	ReasonRole = "role"
	// ReasonInternal is membership of the organization on an internal project.
	ReasonInternal = "internal"
	// ReasonOwner is being an owner of the organization.
	ReasonOwner = "owner"
	// ReasonBreakGlass is open break-glass access (TMS-13).
	ReasonBreakGlass = "break_glass"
)

// Named is a record as a screen shows it.
type Named struct {
	Type string
	UUID uuid.UUID
	Name string
}

// Reason is one way somebody can view a project. Scope and Subject are set for
// ReasonRole only: where the role is given, and to whom.
type Reason struct {
	Kind string
	// Role is viewer, editor, manager, or Custom with CustomRole set.
	Role           string
	CustomRole     *Named
	Scope, Subject *Named
	// ExpiresAt is zero for access without an end.
	ExpiresAt time.Time
}

// grantKey is where a role is given and to whom.
type grantKey struct{ object, subject Object }

// Explanation is what one person can reach at one moment, and why.
type Explanation struct {
	Held
	steps  map[held][]step
	grants map[grantKey][]Reason
}

// Explain reads what a person can reach together with the reasons, on one
// consistent view of the data. It follows the same model as Check, so the
// projects are those of ListObjects. It is not cached.
func (s *Service) Explain(ctx context.Context, orgID, userID int64) (*Explanation, error) {
	out := &Explanation{steps: map[held][]step{}, grants: map[grantKey][]Reason{}}
	err := s.store.explain(ctx, orgID, func(read readTuples, grants readGrants) error {
		var err error
		out.all, err = s.model.follow(ctx, User(userID), read, func(to held, by step) { out.steps[to] = append(out.steps[to], by) })
		if err != nil {
			return err
		}
		rows, err := grants(ctx, userID, out.all[reachKey(TypeTeam, Member)], out.all[reachKey(TypeDepartment, Member)])
		if err != nil {
			return err
		}
		for _, r := range rows {
			key := grantKey{Object{r.ObjectType, r.ObjectID}, Object{r.SubjectType, r.SubjectID}}
			out.grants[key] = append(out.grants[key], toReason(r))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("authz: explain: %w", err)
	}
	return out, nil
}

func toReason(r db.WorkAccessGrantsRow) Reason {
	if r.Relation == ReasonBreakGlass {
		return Reason{Kind: ReasonBreakGlass, Role: Manager, ExpiresAt: r.ExpiresAt.Time}
	}
	out := Reason{
		Kind: ReasonRole, Role: r.Relation, ExpiresAt: r.ExpiresAt.Time,
		Scope:   &Named{Type: r.ObjectType, UUID: r.ObjectUuid, Name: r.ObjectName},
		Subject: &Named{Type: r.SubjectType, UUID: r.SubjectUuid, Name: r.SubjectName},
	}
	if r.RoleUuid.Valid {
		out.CustomRole = &Named{UUID: r.RoleUuid.Bytes, Name: r.RoleName}
	}
	return out
}

// Projects returns the sorted ids of the projects the person can view.
func (e *Explanation) Projects() []int64 { return e.all[reachKey(TypeProject, CanView)] }

// Reasons returns every way the person can view the project. It walks back
// from can_view to the tuples that gave it. Every role gives at least view, so
// all roles given at such a place count.
func (e *Explanation) Reasons(project int64) []Reason {
	out := []Reason{}
	seen := map[held]bool{}
	found := map[grantKey]bool{}
	next := []held{{Object{TypeProject, project}, CanView}}
	for len(next) > 0 {
		h := next[0]
		next = next[1:]
		if seen[h] {
			continue
		}
		seen[h] = true
		for _, by := range e.steps[h] {
			if by.grant == nil {
				next = append(next, by.from)
				continue
			}
			key := grantKey{by.grant.Object, Object{by.grant.Subject.Type, by.grant.Subject.ID}}
			switch {
			case by.grant.Subject.Relation == owner:
				out = append(out, Reason{Kind: ReasonOwner, Role: Manager})
			case by.grant.Subject.Type == TypeOrganization:
				out = append(out, Reason{Kind: ReasonInternal, Role: Viewer})
			case !found[key]:
				found[key] = true
				out = append(out, e.grants[key]...)
			}
		}
	}
	// The order of the walk is that of a map; show the same list every time.
	slices.SortStableFunc(out, compareReasons)
	return out
}

// compareReasons puts the closest scope first, then the name of the subject
// and the role.
func compareReasons(a, b Reason) int {
	return cmp.Or(
		cmp.Compare(reasonRank(a), reasonRank(b)),
		cmp.Compare(subjectName(a), subjectName(b)),
		cmp.Compare(a.Role, b.Role),
		cmp.Compare(customName(a), customName(b)),
	)
}

func reasonRank(r Reason) int {
	if r.Kind != ReasonRole {
		return 3 + slices.Index([]string{ReasonInternal, ReasonOwner, ReasonBreakGlass}, r.Kind)
	}
	return slices.Index([]string{TypeProject, TypeDepartment, TypeOrganization}, r.Scope.Type)
}

func subjectName(r Reason) string {
	if r.Subject == nil {
		return ""
	}
	return r.Subject.Type + r.Subject.Name + r.Subject.UUID.String()
}

func customName(r Reason) string {
	if r.CustomRole == nil {
		return ""
	}
	return r.CustomRole.Name
}
