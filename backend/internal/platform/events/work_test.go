package events

import (
	"slices"
	"testing"

	"github.com/google/uuid"
)

func TestWorkEventsRoundTrip(t *testing.T) {
	t.Parallel()

	names := []string{
		WorkTaskCreated,
		WorkTaskUpdated,
		WorkTaskDeleted,
		WorkRequestCreated,
		WorkRequestUpdated,
		WorkRequestRemoved,
		WorkRequestWaiting,
		WorkRequestRejected,
		WorkTeamCreated,
		WorkTeamUpdated,
		WorkTeamDeleted,
		WorkTeamMemberSet,
		WorkTeamMemberRemoved,
		WorkDepartmentDeleted,
		WorkDepartmentMemberAdded,
		WorkDepartmentMemberRemoved,
		WorkProjectCreated,
		WorkProjectUpdated,
		WorkProjectArchived,
		WorkProjectUnarchived,
		WorkProjectMemberSet,
		WorkProjectMemberRemoved,
		WorkConfigUpdated,
		WorkRoleGranted,
		WorkRoleRevoked,
		WorkCustomRoleCreated,
		WorkCustomRoleUpdated,
		WorkCustomRoleDeleted,
		WorkBreakGlassStarted,
		WorkBreakGlassRevoked,
		WorkBreakGlassExpired,
		WorkAlertRaised,
		WorkAlertAcknowledged,
		WorkAlertRuleUpdated,
		WorkRetentionUpdated,
		WorkRetentionScheduled,
		WorkRetentionCompleted,
		WorkAccessRequestCreated,
		WorkAccessRequestApproved,
		WorkAccessRequestRejected,
		WorkAccessRequestCancelled,
		WorkAccessReviewCreated,
		WorkAccessReviewReviewed,
		WorkAccessReviewCompleted,
		WorkAccessReviewSettingsUpdated,
		WorkChatReviewCreated,
		WorkChatReviewApproved,
		WorkChatReviewRejected,
		WorkChatReviewCancelled,
		WorkChatReviewRevoked,
		WorkMCPApprovalRequested,
		WorkMCPApprovalApproved,
		WorkMCPApprovalRejected,
		WorkMCPApprovalUsed,
		WorkPortalAccountCreated,
		WorkPortalAccountUpdated,
		WorkPortalAccountDeleted,
	}

	const orgID int64 = 42

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			d, ok := LookupDefinition(name)
			if !ok {
				t.Fatalf("%s not registered in domainDefinitions", name)
			}
			if d.Version != 1 {
				t.Fatalf("definition version = %d, want 1", d.Version)
			}
			if d.Webhook {
				t.Fatalf("%s webhook = true, want false", name)
			}

			in := WorkPayload{
				EntityUUID:    uuid.New(),
				ChangedFields: []string{"status", "title"},
			}
			ev, err := NewDomain(name, orgID, in)
			if err != nil {
				t.Fatalf("NewDomain(%s): %v", name, err)
			}
			if ev.Version != 1 {
				t.Fatalf("event version = %d, want 1", ev.Version)
			}
			if ev.TenantID == nil || *ev.TenantID != orgID {
				t.Fatalf("event organization = %v, want %d", ev.TenantID, orgID)
			}

			for k := range ev.Payload {
				if k != "entity_uuid" && k != "changed_fields" {
					t.Fatalf("unexpected payload key %q in %v", k, ev.Payload)
				}
			}
			if len(ev.Payload) != 2 {
				t.Fatalf("payload key count = %d, want 2 (%v)", len(ev.Payload), ev.Payload)
			}

			out, err := DecodePayload[WorkPayload](ev)
			if err != nil {
				t.Fatalf("DecodePayload(%s): %v", name, err)
			}
			if out.EntityUUID != in.EntityUUID {
				t.Fatalf("EntityUUID = %s, want %s", out.EntityUUID, in.EntityUUID)
			}
			if !slices.Equal(out.ChangedFields, in.ChangedFields) {
				t.Fatalf("ChangedFields = %v, want %v", out.ChangedFields, in.ChangedFields)
			}
		})
	}
}
