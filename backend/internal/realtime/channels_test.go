package realtime

import (
	"testing"

	"github.com/google/uuid"
)

func TestWorkChannels(t *testing.T) {
	t.Parallel()

	orgID := uuid.New()
	entityID := uuid.New()

	t.Run("round trip project", func(t *testing.T) {
		ch := WorkProjectChannel(orgID, entityID)
		if ch != "work:"+orgID.String()+":project:"+entityID.String() {
			t.Fatalf("unexpected channel %q", ch)
		}
		gotOrg, gotEntity, ok := ParseWorkProjectChannel(ch)
		if !ok || gotOrg != orgID || gotEntity != entityID {
			t.Fatalf("got (%v, %v, %v), want (%v, %v, true)", gotOrg, gotEntity, ok, orgID, entityID)
		}
		if _, _, ok := ParseWorkTaskChannel(ch); ok {
			t.Fatal("task parser accepted project channel")
		}
		if _, _, ok := ParseWorkChatChannel(ch); ok {
			t.Fatal("chat parser accepted project channel")
		}
	})

	t.Run("round trip task", func(t *testing.T) {
		ch := WorkTaskChannel(orgID, entityID)
		if ch != "work:"+orgID.String()+":task:"+entityID.String() {
			t.Fatalf("unexpected channel %q", ch)
		}
		gotOrg, gotEntity, ok := ParseWorkTaskChannel(ch)
		if !ok || gotOrg != orgID || gotEntity != entityID {
			t.Fatalf("got (%v, %v, %v), want (%v, %v, true)", gotOrg, gotEntity, ok, orgID, entityID)
		}
		if _, _, ok := ParseWorkProjectChannel(ch); ok {
			t.Fatal("project parser accepted task channel")
		}
		if _, _, ok := ParseWorkChatChannel(ch); ok {
			t.Fatal("chat parser accepted task channel")
		}
	})

	t.Run("round trip chat channel", func(t *testing.T) {
		ch := WorkChatChannel(orgID, entityID)
		if ch != "work:"+orgID.String()+":channel:"+entityID.String() {
			t.Fatalf("unexpected channel %q", ch)
		}
		gotOrg, gotEntity, ok := ParseWorkChatChannel(ch)
		if !ok || gotOrg != orgID || gotEntity != entityID {
			t.Fatalf("got (%v, %v, %v), want (%v, %v, true)", gotOrg, gotEntity, ok, orgID, entityID)
		}
		if _, _, ok := ParseWorkProjectChannel(ch); ok {
			t.Fatal("project parser accepted chat channel")
		}
		if _, _, ok := ParseWorkTaskChannel(ch); ok {
			t.Fatal("task parser accepted chat channel")
		}
	})

	invalid := []string{
		"",
		"work:",
		"work:" + orgID.String(),
		"work:" + orgID.String() + ":project",
		"work:" + orgID.String() + ":project:",
		"work:" + orgID.String() + ":project:" + entityID.String() + ":extra",
		"work:" + orgID.String() + ":task:" + entityID.String() + ":",
		"work:" + orgID.String() + ":channel:" + entityID.String() + ":a:b",
		"work:not-a-uuid:project:" + entityID.String(),
		"work:" + orgID.String() + ":project:not-a-uuid",
		"work:" + orgID.String() + ":unknown:" + entityID.String(),
		"inbox:" + orgID.String() + ":" + entityID.String(),
		"org:" + orgID.String(),
	}
	for _, ch := range invalid {
		if _, _, ok := ParseWorkProjectChannel(ch); ok {
			t.Errorf("ParseWorkProjectChannel(%q) = true, want false", ch)
		}
		if _, _, ok := ParseWorkTaskChannel(ch); ok {
			t.Errorf("ParseWorkTaskChannel(%q) = true, want false", ch)
		}
		if _, _, ok := ParseWorkChatChannel(ch); ok {
			t.Errorf("ParseWorkChatChannel(%q) = true, want false", ch)
		}
	}
}
