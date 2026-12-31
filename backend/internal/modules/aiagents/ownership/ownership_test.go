package ownership

import (
	"errors"
	"testing"
)

// Every event in every state.
func TestNext(t *testing.T) {
	t.Parallel()
	open := func(o Owner) State { return State{Owner: o} }
	closed := func(o Owner) State { return State{Owner: o, Closed: true} }
	type want struct {
		state State
		fails bool
	}
	ok := func(s State) want { return want{state: s} }
	fail := want{fails: true}
	states := []State{open(None), open(Human), open(AI), closed(None), closed(Human), closed(AI)}
	for event, wants := range map[Event][]want{
		AIReplied:    {ok(open(AI)), fail, ok(open(AI)), fail, fail, fail},
		AgentReplied: {ok(open(Human)), ok(open(Human)), ok(open(Human)), ok(closed(Human)), ok(closed(Human)), ok(closed(Human))},
		AssignedUser: {ok(open(Human)), ok(open(Human)), ok(open(Human)), ok(closed(Human)), ok(closed(Human)), ok(closed(Human))},
		Unassigned:   {ok(open(None)), ok(open(None)), ok(open(AI)), ok(closed(None)), ok(closed(None)), ok(closed(AI))},
		HandToAI:     {ok(open(AI)), ok(open(AI)), ok(open(AI)), fail, fail, fail},
		Reopened:     {ok(open(None)), ok(open(Human)), ok(open(AI)), ok(open(None)), ok(open(Human)), ok(open(AI))},
		Closed:       {ok(closed(None)), ok(closed(Human)), ok(closed(AI)), ok(closed(None)), ok(closed(Human)), ok(closed(AI))},
		"escalated":  {fail, fail, fail, fail, fail, fail},
	} {
		if len(wants) != len(states) {
			t.Fatalf("%s: %d wants for %d states", event, len(wants), len(states))
		}
		for i, s := range states {
			got, err := Next(s, event)
			if wants[i].fails {
				if !errors.Is(err, ErrTransition) || got != s {
					t.Errorf("%s in %+v: %+v, %v; want an error and no change", event, s, got, err)
				}
				continue
			}
			if err != nil || got != wants[i].state {
				t.Errorf("%s in %+v: %+v, %v; want %+v", event, s, got, err, wants[i].state)
			}
		}
	}
	if _, err := Next(State{Owner: "team"}, Closed); !errors.Is(err, ErrTransition) {
		t.Errorf("unknown owner: %v", err)
	}
}
