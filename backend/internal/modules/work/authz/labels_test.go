package authz

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestLabels(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := &memStore{tuples: tuples(t,
		"team:1 lead user:1",
		"department:2 member team:1#member",
		"department:3 viewer user:1",
		"project:10 parent department:3",
		"project:10 viewer user:5",
		"project:10 manager user:5",
		"project:10 editor team:1#member",
		"project:10 viewer department:2#member",
		"project:10 owner user:9", // not in the model
	)}
	s, err := newService(st, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"department:2#member", "department:3#can_view", "team:1#member", "user:5"}
	if got, err := s.ObjectLabels(ctx, 1, Object{TypeProject, 10}); err != nil || !slices.Equal(got, want) {
		t.Errorf("ObjectLabels = %v, %v; want %v", got, err, want)
	}
	want = []string{"department:2#member", "department:3#can_view", "team:1#member", "user:1"}
	if got, err := s.SubjectLabels(ctx, 1, User(1)); err != nil || !slices.Equal(got, want) {
		t.Errorf("SubjectLabels = %v, %v; want %v", got, err, want)
	}
	if got, err := s.ObjectLabels(ctx, 1, Object{TypeTeam, 1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("labels of a team = %v, %v", got, err)
	}
	if got, err := s.SubjectLabels(ctx, 1, Subject{TypeTeam, 1, Member}); !errors.Is(err, ErrInvalid) {
		t.Errorf("labels of a team subject = %v, %v", got, err)
	}
	st.err = errors.New("db down")
	if got, err := s.ObjectLabels(ctx, 1, Object{TypeProject, 10}); err == nil || got != nil {
		t.Errorf("database down = %v, %v", got, err)
	}
}
