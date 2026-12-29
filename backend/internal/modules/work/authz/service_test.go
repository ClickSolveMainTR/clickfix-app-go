package authz

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
)

// memStore is a store over a list of tuples that counts snapshots.
type memStore struct {
	tuples    []Tuple
	ver       version
	snapshots int
	err       error
}

func (s *memStore) version(context.Context, int64) (version, error) { return s.ver, s.err }

func (s *memStore) snapshot(_ context.Context, _ int64, fn func(version, readTuples) error) error {
	if s.err != nil {
		return s.err
	}
	s.snapshots++
	return fn(s.ver, s.read)
}

func (s *memStore) lasting(_ context.Context, _ int64, _ time.Time, fn func(readTuples) error) error {
	if s.err != nil {
		return s.err
	}
	return fn(s.read)
}

func (s *memStore) explain(_ context.Context, _ int64, fn func(readTuples, readGrants) error) error {
	if s.err != nil {
		return s.err
	}
	return fn(s.read, func(context.Context, int64, []int64, []int64) ([]db.WorkAccessGrantsRow, error) { return nil, nil })
}

func (s *memStore) read(_ context.Context, typ string, ids []int64) ([]Tuple, error) {
	out := []Tuple{}
	for _, t := range s.tuples {
		if t.Subject.Type == typ && slices.Contains(ids, t.Subject.ID) {
			out = append(out, t)
		}
	}
	return out, nil
}

func (s *memStore) on(_ context.Context, _ int64, object Object) ([]Tuple, error) {
	out := []Tuple{}
	for _, t := range s.tuples {
		if t.Object == object {
			out = append(out, t)
		}
	}
	return out, s.err
}

// tuple reads "project:1 viewer team:2#member"; ids are digits.
func tuple(t *testing.T, s string) Tuple {
	t.Helper()
	f := strings.Fields(s)
	id := func(v string) int64 {
		n := int64(0)
		for _, c := range v {
			n = n*10 + int64(c-'0')
		}
		return n
	}
	ot, oid, _ := strings.Cut(f[0], ":")
	st, rest, _ := strings.Cut(f[2], ":")
	sid, srel, _ := strings.Cut(rest, "#")
	return Tuple{Object: Object{ot, id(oid)}, Relation: f[1], Subject: Subject{st, id(sid), srel}}
}

func tuples(t *testing.T, lines ...string) []Tuple {
	t.Helper()
	out := []Tuple{}
	for _, l := range lines {
		out = append(out, tuple(t, l))
	}
	return out
}

func TestReachThroughTeamsAndDepartments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := &memStore{tuples: tuples(t,
		"team:1 lead user:1",
		"team:2 member user:2",
		"team:2 parent team:1",
		"department:1 member team:2#member",
		"department:1 member user:3",
		"department:1 manager user:4",
		"project:10 manager user:1",
		"project:11 editor team:2#member",
		"project:12 viewer department:1#member",
		"project:13 viewer team:1#member",
		// Not in the model: gives nothing.
		"project:14 owner user:1",
		"project:14 viewer project:10#viewer",
		"project:14 can_manage user:1",
	)}
	s, err := newService(st, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		user     int64
		relation string
		typ      string
		want     []int64
	}{
		// The lead of a team is a member; its sub-team's access is not theirs.
		{1, CanView, TypeProject, []int64{10, 13}},
		{1, CanEdit, TypeProject, []int64{10}},
		{1, CanManage, TypeProject, []int64{10}},
		// Through the team and through the team's department.
		{2, CanView, TypeProject, []int64{11, 12}},
		{2, CanEdit, TypeProject, []int64{11}},
		{2, CanManage, TypeProject, []int64{}},
		{3, CanView, TypeProject, []int64{12}},
		// A department manager manages its teams; project 12 is not in it.
		{4, CanManage, TypeDepartment, []int64{1}},
		{4, CanView, TypeProject, []int64{}},
		{5, CanView, TypeProject, []int64{}},
	} {
		got, err := s.ListObjects(ctx, 1, User(c.user), c.relation, c.typ)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("ListObjects(user %d, %s, %s) = %v, %v; want %v", c.user, c.relation, c.typ, got, err, c.want)
		}
		for id := int64(1); id <= 15; id++ {
			ok, err := s.Check(ctx, 1, User(c.user), c.relation, Object{c.typ, id})
			if err != nil || ok != slices.Contains(c.want, id) {
				t.Errorf("Check(user %d, %s, %s:%d) = %v, %v", c.user, c.relation, c.typ, id, ok, err)
			}
		}
	}
}

func TestInvalidQuestions(t *testing.T) {
	t.Parallel()
	s, err := newService(&memStore{}, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	project := Object{TypeProject, 1}
	for name, ask := range map[string]func() (bool, error){
		"stored relation": func() (bool, error) { return s.Check(context.Background(), 1, User(1), Manager, project) },
		"unknown type":    func() (bool, error) { return s.Check(context.Background(), 1, User(1), CanView, Object{"sprint", 1}) },
		// A department works on a dispatched task without can_edit (TMS-61).
		"edit on a task": func() (bool, error) { return s.Check(context.Background(), 1, User(1), CanEdit, Object{TypeTask, 1}) },
		"not on this type": func() (bool, error) {
			return s.Check(context.Background(), 1, User(1), CanView, Object{TypeUser, 1})
		},
		"team subject": func() (bool, error) {
			return s.Check(context.Background(), 1, Subject{TypeTeam, 1, Member}, CanView, project)
		},
		"unknown subject": func() (bool, error) {
			return s.Check(context.Background(), 1, Subject{Type: "contact", ID: 1}, CanView, project)
		},
	} {
		if ok, err := ask(); ok || !errors.Is(err, ErrInvalid) {
			t.Errorf("%s = %v, %v; want ErrInvalid", name, ok, err)
		}
	}
}

// Dispatches are read from their own table (TMS-61).
func TestTaskTuplesAreNotWritten(t *testing.T) {
	t.Parallel()
	m, err := parsedModel()
	if err != nil {
		t.Fatal(err)
	}
	if m.storable(Tuple{Object: Object{TypeTask, 1}, Relation: Viewer, Subject: Subject{TypeDepartment, 1, Member}}) {
		t.Error("a task tuple can be written")
	}
}

// organization 1 has departments 1 and 2 and team 9 without a department;
// department 1 has team 1 > 2 > 3 and project 10, department 2 has team 4 and
// project 20.
func TestRolesReachDown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := &memStore{tuples: tuples(t,
		"department:1 parent organization:1",
		"department:2 parent organization:1",
		"team:9 parent organization:1",
		"team:1 parent department:1",
		"team:2 parent department:1",
		"team:3 parent department:1",
		"team:2 parent team:1",
		"team:3 parent team:2",
		"team:4 parent department:2",
		"project:10 parent department:1",
		"project:20 parent department:2",
		"team:1 lead user:7",
		"team:4 member user:8",

		"organization:1 manager user:1",
		"department:1 manager user:2",
		"department:1 viewer user:3",
		"department:1 editor user:4",
		"team:2 manager user:5",
		"project:10 manager user:6",
		"department:1 viewer team:4#member",
		// Roles add up: a lower one below does not take anything away.
		"department:1 editor user:9",
		"project:10 viewer user:9",
		"department:2 viewer user:9",
	)}
	s, err := newService(st, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	none := []int64{}
	for _, c := range []struct {
		what     string
		user     int64
		relation string
		typ      string
		want     []int64
	}{
		{"organization manager", 1, CanManage, TypeOrganization, []int64{1}},
		{"organization manager", 1, CanManage, TypeDepartment, []int64{1, 2}},
		{"organization manager", 1, CanManage, TypeTeam, []int64{1, 2, 3, 4, 9}},
		{"organization manager", 1, CanManage, TypeProject, []int64{10, 20}},
		{"department manager", 2, CanManage, TypeOrganization, none},
		{"department manager", 2, CanView, TypeDepartment, []int64{1}},
		{"department manager", 2, CanManage, TypeTeam, []int64{1, 2, 3}},
		{"department manager", 2, CanManage, TypeProject, []int64{10}},
		{"department viewer", 3, CanView, TypeProject, []int64{10}},
		{"department viewer", 3, CanEdit, TypeProject, none},
		{"department editor", 4, CanEdit, TypeProject, []int64{10}},
		{"department editor", 4, CanManage, TypeProject, none},
		{"team manager", 5, CanManage, TypeTeam, []int64{2, 3}},
		{"team manager", 5, CanView, TypeProject, none},
		{"project manager", 6, CanManage, TypeProject, []int64{10}},
		{"project manager", 6, CanView, TypeDepartment, none},
		{"team lead", 7, CanView, TypeTeam, none},
		{"team lead", 7, CanView, TypeProject, none},
		{"member of a team with a role", 8, CanView, TypeProject, []int64{10}},
		{"member of a team with a role", 8, CanView, TypeTeam, []int64{1, 2, 3}},
		{"roles add up", 9, CanEdit, TypeProject, []int64{10}},
		{"roles add up", 9, CanView, TypeProject, []int64{10, 20}},
	} {
		got, err := s.ListObjects(ctx, 1, User(c.user), c.relation, c.typ)
		if err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %s on %s = %v, %v; want %v", c.what, c.relation, c.typ, got, err, c.want)
		}
	}
}

func TestReachInheritsAndEndsOnCycles(t *testing.T) {
	t.Parallel()
	m, err := parseModel(`model
  schema 1.1
type user
type folder
  relations
    define parent: [folder]
    define manager: [user, folder#can_manage]
    define can_manage: manager or can_manage from parent
`)
	if err != nil {
		t.Fatal(err)
	}
	st := &memStore{tuples: tuples(t,
		"folder:1 manager user:1",
		"folder:2 parent folder:1",
		"folder:3 parent folder:2",
		"folder:1 parent folder:3", // a cycle
		"folder:4 manager folder:3#can_manage",
		"folder:5 parent folder:6", // nobody reaches 6
	)}
	got, err := m.reach(context.Background(), User(1), st.read)
	if err != nil || !slices.Equal(got["folder#can_manage"], []int64{1, 2, 3, 4}) {
		t.Errorf("reach = %v, %v", got, err)
	}
	if got, err := m.reach(context.Background(), User(2), st.read); err != nil || len(got) != 0 {
		t.Errorf("stranger reaches %v, %v", got, err)
	}
}

func TestParseModelRefusesWhatItDoesNotKnow(t *testing.T) {
	t.Parallel()
	head := "model\n  schema 1.1\ntype user\ntype doc\n  relations\n    define a: [user]\n"
	if _, err := parseModel(head); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"define b: [user] but not a", "define b: a and a", "define b: [user:*]", "define b: [user with cond]",
		"define b: missing", "define b: [group]", "define b: [user#member]", "define b: a from missing",
		"define b: a from a", "define a: [user]", "define b: (a or a)", "define b: a or [user]", "condition x", "type user",
	} {
		if _, err := parseModel(head + "    " + line + "\n"); err == nil {
			t.Errorf("%q was accepted", line)
		}
	}
	if _, err := parseModel(strings.Replace(head, "1.1", "1.2", 1)); err == nil {
		t.Error("schema 1.2 was accepted")
	}
}

func TestCache(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1})
	t.Cleanup(func() { _ = rdb.Close() })
	st := &memStore{ver: version{change: 1}, tuples: tuples(t, "project:1 viewer user:1")}
	s, err := newService(st, rdb, "test")
	if err != nil {
		t.Fatal(err)
	}
	check := func(what string, org, user int64, want bool, snapshots int) {
		t.Helper()
		ok, err := s.Check(ctx, org, User(user), CanView, Object{TypeProject, 1})
		if err != nil || ok != want || st.snapshots != snapshots {
			t.Errorf("%s: %v, %v with %d snapshots; want %v with %d", what, ok, err, st.snapshots, want, snapshots)
		}
	}
	check("first", 1, 1, true, 1)
	check("cached", 1, 1, true, 1)
	check("another user", 1, 2, false, 2)
	check("an empty answer is cached too", 1, 2, false, 2)
	check("another organization has its own entry", 2, 1, true, 3)
	for _, key := range mr.Keys() {
		if mr.TTL(key) != cacheTTL || !strings.HasPrefix(key, "app:test:workauthz:") {
			t.Errorf("key %s ttl %v", key, mr.TTL(key))
		}
	}

	st.tuples, st.ver = nil, version{change: 2}
	check("revoked with a new version", 1, 1, false, 4)
	st.ver.boundary = 7
	check("a temporary role ended", 1, 1, false, 5)

	st.err = errors.New("db down")
	if ok, err := s.Check(ctx, 1, User(1), CanView, Object{TypeProject, 1}); ok || err == nil {
		t.Errorf("database down = %v, %v; want no and an error", ok, err)
	}
	st.err = nil
	mr.Close()
	check("redis down", 1, 1, false, 6)
}
