package demoseed

import (
	"context"
	"crypto/sha256"
	"encoding/json"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/google/uuid"
)

// seedMCPApprovals adds a request of an AI client that waits in the panel:
// the manager of the private project E-Fatura asked from a chat to read it
// (TMS-70). The connection is made up, so the client name stays empty.
func (s *seeder) seedMCPApprovals(ctx context.Context) error {
	project := s.projects["EF"]
	user := s.users["emre.koc"].ID
	args, err := json.Marshal(map[string]any{"project_uuid": project.Uuid.String()})
	if err != nil {
		return err
	}
	hash := sha256.Sum256(args)
	row, err := s.q.CreateWorkMCPApproval(ctx, db.CreateWorkMCPApprovalParams{
		OrganizationID: s.org.ID, Kind: model.MCPPrivateProject, ProjectID: i8(project.ID), Tool: "work_private_access_request",
		ArgumentsHash: hash[:], Arguments: args, RequestedBy: user, TokenFamily: uuid.New(), GrantUuid: uuid.New(), PendingHours: 24,
	})
	if err != nil {
		return err
	}
	return audit.Append(ctx, s.q, s.org.ID, usecase.MCPApprovalAudit(user, "requested", row.Uuid, row.Kind, row.Tool))
}
