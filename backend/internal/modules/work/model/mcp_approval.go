package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// MCPApprovalResource is the audit resource of MCP approvals (TMS-66, TMS-70).
const MCPApprovalResource = "work.mcp_approvals"

// MCPResource is the audit resource of the MCP tool calls (TMS-65).
const MCPResource = "work.mcp"

// Kinds of MCP approvals.
const (
	// MCPPrivateProject opens the content of one private project to one MCP
	// connection for an hour.
	MCPPrivateProject = "private_project"
	// MCPSensitiveTool lets one call of a sensitive tool run once, with exactly
	// the arguments it was asked with.
	MCPSensitiveTool = "sensitive_tool"
)

// States of an MCP approval. Expired: nobody decided in time, or the hour of
// an approval is over.
const (
	MCPApprovalPending  = "pending"
	MCPApprovalApproved = "approved"
	MCPApprovalRejected = "rejected"
	MCPApprovalUsed     = "used"
	MCPApprovalExpired  = "expired"
)

// MCPApprovalStates lists the states in display order.
var MCPApprovalStates = []string{MCPApprovalPending, MCPApprovalApproved, MCPApprovalRejected, MCPApprovalUsed, MCPApprovalExpired}

// Errors of MCP approvals.
var (
	ErrMCPApprovalNotFound = errors.New("MCP approval not found")
	ErrMCPApprovalDecided  = errors.New("the request is not pending any more")
	// ErrMCPApprovalPanelOnly: a decision did not come from a person in the
	// panel (an integration, support staff or somebody signed in as another
	// person).
	ErrMCPApprovalPanelOnly = errors.New("MCP requests are decided by the person who asked, in their own panel session")
	// ErrMCPApprovalRequired: the tool waits for an approval in the panel.
	ErrMCPApprovalRequired = errors.New("this call needs an approval in the panel")
	// ErrMCPProjectHidden: the project does not exist or the user may not do
	// this in it; the answer is the same for both.
	ErrMCPProjectHidden = errors.New("the project was not found or the user may not do this there")
)

// MCPApproval is one request of an MCP connection, as the panel shows it.
type MCPApproval struct {
	UUID uuid.UUID `json:"uuid"`
	Kind string    `json:"kind"`
	// Tool is the MCP tool name.
	Tool    string      `json:"tool"`
	Project *ProjectRef `json:"project"`
	// Arguments of the call with personal values masked.
	Arguments map[string]any `json:"arguments"`
	// ClientName is the MCP client the connection was made with.
	ClientName     string     `json:"client_name"`
	Status         string     `json:"status"`
	CreatedAt      time.Time  `json:"created_at"`
	DecidedAt      *time.Time `json:"decided_at"`
	DecisionReason *string    `json:"decision_reason"`
	// ExpiresAt: until when a pending request can be decided, or when an
	// approval ends.
	ExpiresAt time.Time  `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at"`
}

// MCPApprovalFilter selects the caller's requests.
type MCPApprovalFilter struct {
	Status        string
	Limit, Offset int32
}

// MCPApprovalRejection is the optional reason of a refusal.
type MCPApprovalRejection struct {
	Reason string `json:"reason"`
}
