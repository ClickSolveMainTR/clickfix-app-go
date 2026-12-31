// Package repository owns AI conversation workflow persistence.
package repository

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/aiagents/model"
	billingrepo "github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/billing/repository"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type Store struct{ *billingrepo.Repository }

func (s *Store) Config(ctx context.Context, org int64) (model.Config, int32, error) {
	row, err := s.Q.AIAgentConfig(ctx, org)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.DefaultConfig(), 0, nil
	}
	if err != nil {
		return model.Config{}, 0, err
	}
	var out model.Config
	if err = json.Unmarshal(row.Config, &out); err != nil {
		return out, 0, err
	}
	out.ReplyWaitLimit = out.ReplyWaitSeconds()
	out.OwnerRule = row.OwnerRule
	return out, row.Revision, nil
}

// EnableChannel adds channelType to the organization's agent channels when
// a config exists and its mode is not off (CF-243). It reports whether the
// config changed; a missing/off config or an already listed type is a no-op.
func (s *Store) EnableChannel(ctx context.Context, org int64, channelType string) (bool, error) {
	if channelType == "" || len(channelType) > 100 {
		return false, model.ErrInvalid
	}
	_, err := s.Q.AIAgentEnableChannel(ctx, db.AIAgentEnableChannelParams{OrganizationID: org, ChannelType: channelType})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
func (s *Store) SaveConfig(ctx context.Context, org, actor int64, in model.Config) (int32, error) {
	if err := in.Validate(); err != nil {
		return 0, err
	}
	in.ReplyWaitLimit = in.ReplyWaitSeconds()
	raw, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	row, err := s.Q.AIAgentSaveConfig(ctx, db.AIAgentSaveConfigParams{OrganizationID: org, Config: raw, UpdatedBy: pgtype.Int8{Int64: actor, Valid: actor > 0}})
	return row.Revision, err
}
