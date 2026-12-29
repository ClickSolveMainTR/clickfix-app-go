package model

import (
	"time"

	"github.com/google/uuid"
)

// RetentionResource is the activity resource of retention (TMS-83).
const RetentionResource = "work.retention"

// RetentionPeriods says after how many days each type of data is destroyed;
// nil keeps it forever.
type RetentionPeriods struct {
	DeletedTaskDays    *int32 `json:"deleted_task_days"`
	TimeEntryDays      *int32 `json:"time_entry_days"`
	AccessRecordDays   *int32 `json:"access_record_days"`
	ChannelMessageDays *int32 `json:"channel_message_days"`
	DepartedMemberDays *int32 `json:"departed_member_days"`
}

// RetentionCounts is how much a run destroys.
type RetentionCounts struct {
	DeletedTasks    int64 `json:"deleted_tasks"`
	TaskFiles       int64 `json:"task_files"`
	TimeEntries     int64 `json:"time_entries"`
	AccessRecords   int64 `json:"access_records"`
	ChannelMessages int64 `json:"channel_messages"`
	DepartedMembers int64 `json:"departed_members"`
}

// Retention is the policy of an organization. NextRunAt is nil while every
// period is; Due is what the next run would destroy as things are now.
type Retention struct {
	Periods    RetentionPeriods `json:"periods"`
	NextRunAt  *time.Time       `json:"next_run_at"`
	NotifiedAt *time.Time       `json:"notified_at"`
	Due        RetentionCounts  `json:"due"`
}

// DestructionReport is the record of one run. FinishedAt is nil while it goes on.
type DestructionReport struct {
	UUID       uuid.UUID        `json:"uuid"`
	StartedAt  time.Time        `json:"started_at"`
	FinishedAt *time.Time       `json:"finished_at"`
	Periods    RetentionPeriods `json:"periods"`
	Destroyed  RetentionCounts  `json:"destroyed"`
}
