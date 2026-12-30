package model

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// The code map of a project (CF-292): its repository and the modules of its
// software. The organization turns it on; off it is not there at all.
var (
	// ErrCodeMapDisabled: the organization has not turned the code map on.
	ErrCodeMapDisabled = errors.New("the code map is off in this organization")
	// ErrCodeRepositoryNotFound: the project has no repository.
	ErrCodeRepositoryNotFound = errors.New("the project has no repository")
	// ErrCodeModuleNotFound: no such module on the project.
	ErrCodeModuleNotFound = errors.New("module not found")
	// ErrCodeModuleTaken: the project has a module of that name.
	ErrCodeModuleTaken = errors.New("the project already has a module of this name")
	// ErrCodeAppNotInstalled: the platform's GitHub App is not installed on the repository.
	ErrCodeAppNotInstalled = errors.New("the ClickFix GitHub App is not installed on the repository")
	// ErrCodeAppUnavailable: the platform has no GitHub App to read repositories with.
	ErrCodeAppUnavailable = errors.New("reading repositories is not set up on this server")
	// ErrCodeRepositoryUnreadable: the repository or its branch could not be read.
	ErrCodeRepositoryUnreadable = errors.New("the repository or its branch could not be read")
)

// CodeModuleResource is the audit resource of the modules of the code map.
const CodeModuleResource = "work.code_modules"

// CodeModule sources.
const (
	CodeModuleExtracted = "extracted"
	CodeModuleManual    = "manual"
)

// CodeSettings is the organization's switch.
type CodeSettings struct {
	Enabled   bool `json:"enabled"`
	CanManage bool `json:"can_manage"`
}

// CodeSettingsInput replaces the switch.
type CodeSettingsInput struct {
	Enabled *bool `json:"enabled"`
}

// CodeRepository is the repository of a project.
type CodeRepository struct {
	UUID        uuid.UUID  `json:"uuid"`
	Provider    string     `json:"provider"`
	Repository  string     `json:"repository"`
	Branch      string     `json:"branch"`
	ExtractedAt *time.Time `json:"extracted_at"`
	Commit      string     `json:"commit"`
}

// CodeRepositoryInput links a repository: owner/name or its address.
type CodeRepositoryInput struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
}

// CodeModule is one module of the map.
type CodeModule struct {
	UUID        uuid.UUID `json:"uuid"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Paths       []string  `json:"paths"`
	Owners      []string  `json:"owners"`
	Source      string    `json:"source"`
	// Edited: a person changed the extracted module; extracting again keeps it.
	Edited bool `json:"edited"`
}

// CodeModuleInput creates or replaces a module.
type CodeModuleInput struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Paths       []string `json:"paths"`
	Owners      []string `json:"owners"`
}

// CodeMap is the repository and modules of a project.
type CodeMap struct {
	Repository *CodeRepository `json:"repository"`
	Modules    []CodeModule    `json:"modules"`
	CanManage  bool            `json:"can_manage"`
}

// CodeExtraction says what an extraction changed.
type CodeExtraction struct {
	CodeMap
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Removed int `json:"removed"`
	// Kept are extracted modules people edited, left as they are.
	Kept int `json:"kept"`
	// Truncated: the repository is too large to list every file.
	Truncated bool `json:"truncated"`
}

// CodeModuleChoice sets or clears the module of a task or a request.
type CodeModuleChoice struct {
	ModuleUUID *uuid.UUID `json:"module_uuid"`
}

// CodeModuleOf is the module of a task or a request; Module is null for none.
type CodeModuleOf struct {
	Module    *CodeModule `json:"module"`
	CanChange bool        `json:"can_change"`
}
