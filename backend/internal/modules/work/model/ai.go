package model

import "errors"

// Rules of work management on AI (TMS-72). They come on top of the AI policy
// and the plan of the organization, whose errors are those of aicore.
var (
	ErrAIDisabled        = errors.New("AI is turned off for work management")
	ErrAIProjectDisabled = errors.New("AI is turned off for this project")
	ErrAICustomerData    = errors.New("text of customers may not be sent to AI")
)

// AIContent says whose text a call sends. It has no default: a caller that
// does not know must treat it as a customer's.
type AIContent string

const (
	// AIContentInternal was written by members of the organization only.
	AIContentInternal AIContent = "internal"
	// AIContentCustomer holds text of a customer, also when mixed with ours.
	AIContentCustomer AIContent = "customer"
)

// AISettings is what the organization allows for work management.
type AISettings struct {
	Enabled bool `json:"enabled"`
	// CustomerData: text of customers may be sent, always masked.
	CustomerData bool `json:"customer_data"`
	// Providers are the approved providers; without one nothing is sent.
	Providers []string `json:"providers"`
	// KnownProviders are the ones that can be approved.
	KnownProviders []string `json:"known_providers"`
	CanManage      bool     `json:"can_manage"`
}

// AISettingsInput replaces the settings.
type AISettingsInput struct {
	Enabled      *bool     `json:"enabled"`
	CustomerData *bool     `json:"customer_data"`
	Providers    *[]string `json:"providers"`
}

// AIAvailability says whether AI works on a project and, when not, the code a
// call would get.
type AIAvailability struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
	// CustomerData: text of customers may be sent as well.
	CustomerData bool `json:"customer_data"`
}
