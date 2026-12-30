package usecase

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/conversations/repository"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/channels"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
)

// CF-175: monthly sending limit per WhatsApp number (decisions of 31 Dec).
//
//   - Every outgoing WhatsApp message counts against the number it is sent
//     from, replies inside the 24-hour window included.
//   - When the number is full, only business-initiated messages (sent outside
//     the window, i.e. templates that open a conversation) stop. Replies inside
//     the window go out and are still counted. Inbound messages never pass here.
//   - A send reserves a slot first, so concurrent sends cannot pass the limit;
//     the slot is counted once the provider accepted the message and given
//     back when the send failed or Meta rejected it later. The reservation's
//     state makes a retried send or a repeated webhook count only once.
//   - The limit comes from the plan feature below (plans and overrides are
//     edited by the platform admin; unlimited by default). A month starts at
//     zero, in Turkey time, with no carry-over.
//
// The rule lives where every channel's send passes (Post and Deliver), so the
// panel, the API, automations, the AI agent and mobile all follow it.
const (
	// FeatureWhatsAppMessages is the plan feature holding the monthly limit
	// per number.
	FeatureWhatsAppMessages = "whatsapp.messages_per_number"
	// CodeWhatsAppSendLimit is the error code of a business-initiated send
	// stopped by a full number.
	CodeWhatsAppSendLimit = "WHATSAPP_SEND_LIMIT_REACHED"
	// failSendLimit is the reason stored on a message stopped at delivery.
	failSendLimit = "whatsapp_send_limit"
)

// SendQuota reads the plan limit. The entitlements module implements it;
// nil leaves the rule off (the CHANNELS_WHATSAPP_LIMIT flag decides).
type SendQuota interface {
	CheckLimit(ctx context.Context, org int64, key string, used, delta int64) (entitlement.Decision, error)
}

// WithSendQuota turns the per-number monthly sending limit on.
func (s *Service) WithSendQuota(q SendQuota) *Service { s.quota = q; return s }

var trt = time.FixedZone("TRT", 3*60*60)

// sendPeriod is the first day of the month (Turkey time) that t falls in.
func sendPeriod(t time.Time) pgtype.Date {
	t = t.In(trt)
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC), Valid: true}
}

// sendLimitApplies reports whether a send on this instance is metered.
func (s *Service) sendLimitApplies(inst channels.Instance) bool {
	return s.quota != nil && inst.Type == channels.TypeWhatsApp
}

// quotaBlock asks the plan whether one more message fits after used. It
// returns an *entitlement.Error with CodeWhatsAppSendLimit when the number is
// full, nil when it fits or when this rule does not apply (no live plan or a
// read-only subscription are other gates' business), and any other error as
// is.
func (s *Service) quotaBlock(ctx context.Context, orgID, used int64) error {
	_, err := s.quota.CheckLimit(ctx, orgID, FeatureWhatsAppMessages, used, 1)
	if err == nil {
		return nil
	}
	var e *entitlement.Error
	if !errors.As(err, &e) {
		return err
	}
	if e.Code != entitlement.CodeLimitExceeded {
		return nil
	}
	return &entitlement.Error{Code: CodeWhatsAppSendLimit, Feature: FeatureWhatsAppMessages, Limit: e.Limit, Used: e.Used}
}

// checkSendLimit is the early check of Post: a business-initiated template on
// a full number is refused before it is stored, so the caller gets the error.
// Delivery checks again under a lock (reserveSend).
func (s *Service) checkSendLimit(ctx context.Context, conv db.Conversation) error {
	if s.quota == nil || !conv.ChannelInstanceID.Valid {
		return nil
	}
	inst, adapter, err := s.instances.Instance(ctx, conv.OrganizationID, conv.ChannelInstanceID.Int64)
	if err != nil || !s.sendLimitApplies(inst) {
		return nil // delivery reports a missing channel
	}
	if channels.WindowOpen(adapter.Capabilities(), conv.LastInboundAt.Time, s.now()) {
		return nil
	}
	used, err := s.store.Q().GetWhatsAppSendCount(ctx, db.GetWhatsAppSendCountParams{
		OrganizationID: conv.OrganizationID, ChannelInstanceID: inst.ID, PeriodStart: sendPeriod(s.now()),
	})
	if err != nil {
		return err
	}
	return s.quotaBlock(ctx, conv.OrganizationID, used)
}

// reserveSend takes a slot for message m on the instance's current month.
// initiated is true for a business-initiated message, the only kind a full
// number stops. A message that already holds a slot (a retried delivery)
// keeps it.
func (s *Service) reserveSend(ctx context.Context, m db.Message, instanceID int64, initiated bool) error {
	period := sendPeriod(s.now())
	return s.store.InTx(ctx, func(ctx context.Context, tx *repository.Tx) error {
		r, err := tx.Q.GetWhatsAppSendReservation(ctx, db.GetWhatsAppSendReservationParams{OrganizationID: m.OrganizationID, MessageID: m.ID})
		if err == nil && r.State != "released" {
			return nil
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := tx.Q.EnsureWhatsAppSendCount(ctx, db.EnsureWhatsAppSendCountParams{
			OrganizationID: m.OrganizationID, ChannelInstanceID: instanceID, PeriodStart: period,
		}); err != nil {
			return err
		}
		c, err := tx.Q.LockWhatsAppSendCount(ctx, db.LockWhatsAppSendCountParams{
			OrganizationID: m.OrganizationID, ChannelInstanceID: instanceID, PeriodStart: period,
		})
		if err != nil {
			return err
		}
		if initiated {
			if err := s.quotaBlock(ctx, m.OrganizationID, int64(c.Used)+int64(c.Reserved)); err != nil {
				return err
			}
		}
		if err := tx.Q.UpsertWhatsAppSendReservation(ctx, db.UpsertWhatsAppSendReservationParams{
			MessageID: m.ID, OrganizationID: m.OrganizationID, ChannelInstanceID: instanceID, PeriodStart: period,
		}); err != nil {
			return err
		}
		return tx.Q.AdjustWhatsAppSendCount(ctx, db.AdjustWhatsAppSendCountParams{
			ReservedDelta: 1, OrganizationID: m.OrganizationID, ChannelInstanceID: instanceID, PeriodStart: period,
		})
	})
}

// countSend turns the message's slot into a counted message, inside the
// transaction that marks it sent. Messages without a slot are not metered.
func countSend(ctx context.Context, tx *repository.Tx, orgID, messageID int64) error {
	r, err := tx.Q.CountWhatsAppSendReservation(ctx, db.CountWhatsAppSendReservationParams{OrganizationID: orgID, MessageID: messageID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return tx.Q.AdjustWhatsAppSendCount(ctx, db.AdjustWhatsAppSendCountParams{
		UsedDelta: 1, ReservedDelta: -1, OrganizationID: orgID, ChannelInstanceID: r.ChannelInstanceID, PeriodStart: r.PeriodStart,
	})
}

// releaseSend gives the message's slot back: a send that failed, or one Meta
// rejected after accepting it, does not count. Calling it again changes
// nothing.
func (s *Service) releaseSend(ctx context.Context, orgID, messageID int64) error {
	if s.quota == nil {
		return nil
	}
	return s.store.InTx(ctx, func(ctx context.Context, tx *repository.Tx) error {
		r, err := tx.Q.ReleaseWhatsAppSendReservation(ctx, db.ReleaseWhatsAppSendReservationParams{OrganizationID: orgID, MessageID: messageID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		p := db.AdjustWhatsAppSendCountParams{OrganizationID: orgID, ChannelInstanceID: r.ChannelInstanceID, PeriodStart: r.PeriodStart}
		if r.PreviousState == "counted" {
			p.UsedDelta = -1
		} else {
			p.ReservedDelta = -1
		}
		return tx.Q.AdjustWhatsAppSendCount(ctx, p)
	})
}

// isSendLimit reports whether err is the full-number refusal.
func isSendLimit(err error) bool {
	var e *entitlement.Error
	return errors.As(err, &e) && e.Code == CodeWhatsAppSendLimit
}
