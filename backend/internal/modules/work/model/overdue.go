package model

// OverdueSettings say whether the managers hear of an overdue task at once
// (CF-297); off until the organization turns it on.
type OverdueSettings struct {
	Enabled   bool `json:"enabled"`
	CanManage bool `json:"can_manage"`
}

// OverdueSettingsInput changes them.
type OverdueSettingsInput struct {
	Enabled *bool `json:"enabled"`
}
