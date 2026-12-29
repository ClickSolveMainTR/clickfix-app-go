package authz

import (
	"context"
	"slices"
)

// readTuples returns the tuples whose subject is one of the records of a type.
type readTuples func(ctx context.Context, subjectType string, ids []int64) ([]Tuple, error)

// reached is everything one person can reach: "project#can_view" -> sorted
// ids. "member" of a team, department or organization and "organization#owner"
// are for SubjectLabels.
type reached map[string][]int64

func reachKey(typ, relation string) string { return typ + "#" + relation }

// held is one relation the person has on an object.
type held struct {
	object   Object
	relation string
}

// reach follows the tuples from the subject until nothing new is found. Check
// and ListObjects both answer from the result, so they always agree. The model
// has only unions: every step adds, cycles end by themselves and the order
// does not matter.
func (m model) reach(ctx context.Context, subject Subject, read readTuples) (reached, error) {
	return m.follow(ctx, subject, read, nil)
}

// step is one way to a relation: from what the person already had, or straight
// from the person (zero from). grant is the tuple that gave it, nil when the
// relation follows from another one on the same object or above it.
type step struct {
	from  held
	grant *Tuple
}

// follow is reach that also tells note, when set, every step it takes.
func (m model) follow(ctx context.Context, subject Subject, read readTuples, note func(to held, by step)) (reached, error) {
	seen := map[held]bool{}
	bySubject := map[Object][]Tuple{}
	next := []held{}
	add := func(object Object, relation string, by step) {
		h := held{object, relation}
		if note != nil {
			note(h, by)
		}
		if !seen[h] {
			seen[h] = true
			next = append(next, h)
		}
	}
	// load reads the tuples of objects that are not loaded yet.
	load := func(objects []Object) error {
		ids := map[string][]int64{}
		for _, o := range objects {
			if _, ok := bySubject[o]; !ok && m.isSubject(o.Type) {
				bySubject[o] = nil
				ids[o.Type] = append(ids[o.Type], o.ID)
			}
		}
		for typ, list := range ids {
			tuples, err := read(ctx, typ, list)
			if err != nil {
				return err
			}
			for _, t := range tuples {
				// A tuple the model does not know (any more) gives nothing.
				if m.allows(t) {
					o := Object{Type: t.Subject.Type, ID: t.Subject.ID}
					bySubject[o] = append(bySubject[o], t)
				}
			}
		}
		return nil
	}

	start := Object{Type: subject.Type, ID: subject.ID}
	if err := load([]Object{start}); err != nil {
		return nil, err
	}
	for _, t := range bySubject[start] {
		if t.Subject.Relation == "" {
			add(t.Object, t.Relation, step{grant: &t})
		}
	}
	for len(next) > 0 {
		round := next
		next = nil
		objects := make([]Object, 0, len(round))
		for _, h := range round {
			objects = append(objects, h.object)
		}
		if err := load(objects); err != nil {
			return nil, err
		}
		for _, h := range round {
			for name, def := range m[h.object.Type] {
				if slices.Contains(def.computed, h.relation) {
					add(h.object, name, step{from: h})
				}
			}
			for _, t := range bySubject[h.object] {
				if t.Subject.Relation == h.relation {
					add(t.Object, t.Relation, step{from: h, grant: &t})
				}
				if t.Subject.Relation != "" {
					continue
				}
				for name, def := range m[t.Object.Type] {
					if slices.Contains(def.from, fromRef{h.relation, t.Relation}) {
						add(t.Object, name, step{from: h})
					}
				}
			}
		}
	}

	out := reached{}
	for h := range seen {
		if h.relation == Member || h.relation == owner || m.asks(h.object.Type, h.relation) {
			key := reachKey(h.object.Type, h.relation)
			out[key] = append(out[key], h.object.ID)
		}
	}
	for _, ids := range out {
		slices.Sort(ids)
	}
	return out, nil
}

// isSubject reports whether tuples can name the type as subject.
func (m model) isSubject(typ string) bool {
	for _, relations := range m {
		for _, def := range relations {
			if slices.ContainsFunc(def.direct, func(d ref) bool { return d.typ == typ }) {
				return true
			}
		}
	}
	return false
}
