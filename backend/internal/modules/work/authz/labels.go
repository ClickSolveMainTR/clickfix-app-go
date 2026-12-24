package authz

import (
	"context"
	"fmt"
	"slices"
)

// Visibility labels let an index or a notification filter by access without
// asking per record (TMS-10). A record carries the labels of its project, a
// person carries their own, and the person may view the project exactly when
// the two lists share a label:
//
//	user:5                this person
//	team:3#member         the members of team 3
//	department:2#can_view whoever can view department 2
//	organization:1#member every member, on internal projects
//	organization:1#owner  the owners, on every project
//
// Labels are internal ids: never send them to the browser.

// label writes a subject the way the model names it.
func label(s Subject) string {
	if s.Relation == "" {
		return fmt.Sprintf("%s:%d", s.Type, s.ID)
	}
	return fmt.Sprintf("%s:%d#%s", s.Type, s.ID, s.Relation)
}

// ObjectLabels returns the sorted labels of everyone who can view a project,
// or will once their temporary role starts; Check has the last word.
// They change with its roles, owner department and privacy, not when people
// join or leave a team or department. A private project has only user labels and
// the label of the owners.
func (s *Service) ObjectLabels(ctx context.Context, orgID int64, object Object) ([]string, error) {
	if object.Type != TypeProject {
		return nil, fmt.Errorf("%w: %s has no labels", ErrInvalid, object.Type)
	}
	tuples, err := s.store.on(ctx, orgID, object)
	if err != nil {
		return nil, fmt.Errorf("authz: read tuples: %w", err)
	}
	out := []string{}
	for _, t := range tuples {
		if !s.model.allows(t) {
			continue
		}
		subject := t.Subject
		if t.Relation == Parent {
			subject.Relation = CanView
		}
		out = append(out, label(subject))
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// SubjectLabels returns the sorted labels one person carries.
func (s *Service) SubjectLabels(ctx context.Context, orgID int64, subject Subject) ([]string, error) {
	if subject != User(subject.ID) {
		return nil, fmt.Errorf("%w: cannot ask about %+v", ErrInvalid, subject)
	}
	all, err := s.reached(ctx, orgID, subject)
	if err != nil {
		return nil, err
	}
	out := []string{label(subject)}
	for _, r := range []ref{{TypeTeam, Member}, {TypeDepartment, Member}, {TypeDepartment, CanView}, {TypeOrganization, Member}, {TypeOrganization, owner}} {
		for _, id := range all[reachKey(r.typ, r.relation)] {
			out = append(out, label(Subject{Type: r.typ, ID: id, Relation: r.relation}))
		}
	}
	slices.Sort(out)
	return out, nil
}
