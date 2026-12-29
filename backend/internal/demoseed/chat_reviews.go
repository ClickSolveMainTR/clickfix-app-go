package demoseed

import (
	"context"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/audit"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// demoChat is what the reviews are about: the channel of the Destek department.
var demoChat = []struct {
	user, body string
	hoursAgo   int
}{
	{"elif.kara", "Yeni nöbet listesini panoya astım, bir hata görürseniz buraya yazın.", 74},
	{"burak.sahin", "Cumartesi iki kişi görünüyor, biri fazla.", 73},
	{"zeynep.aydin", "Ben cumartesiyi alabilirim.", 50},
	{"elif.kara", "Teşekkürler, listeyi güncelledim.", 49},
}

// demoChatReviews are a review that ended and one that waits (TMS-64).
var demoChatReviews = []struct{ user, reason, by string }{
	{"mert.demir", "Nöbet değişikliğiyle ilgili bir şikâyet inceleniyor.", "selin.arslan"},
	{"mert.demir", "Aynı şikâyet için ek bilgi gerekiyor.", ""},
}

// seedChatReviews adds the channel, its messages and the reviews with their
// audit log.
func (s *seeder) seedChatReviews(ctx context.Context, tx pgx.Tx) error {
	d := s.departments["Destek"]
	thread, err := s.q.CreateWorkChannelThread(ctx, db.CreateWorkChannelThreadParams{OrganizationID: s.org.ID, Title: d.Name, CreatedBy: s.users["elif.kara"].ID})
	if err != nil {
		return err
	}
	if _, err := s.q.InsertWorkChannelForDepartment(ctx, db.InsertWorkChannelForDepartmentParams{OrganizationID: s.org.ID, ThreadID: thread.ID, DepartmentID: i8(d.ID)}); err != nil {
		return err
	}
	for _, m := range demoChat {
		if _, err := tx.Exec(ctx, `INSERT INTO internal_messages (organization_id, thread_id, sender_id, body, client_id, created_at)
			VALUES ($1, $2, $3, $4, gen_random_uuid(), now() - make_interval(hours => $5))`, s.org.ID, thread.ID, s.users[m.user].ID, m.body, m.hoursAgo); err != nil {
			return err
		}
	}
	now, err := s.q.WorkNow(ctx)
	if err != nil {
		return err
	}
	for _, r := range demoChatReviews {
		user := s.users[r.user].ID
		row, err := s.q.CreateWorkChatReview(ctx, db.CreateWorkChatReviewParams{
			OrganizationID: s.org.ID, ChannelUuid: thread.Uuid, RequestedBy: user, Reason: r.reason, DurationHours: 24,
			RangeFrom: pgtype.Timestamptz{Time: now.Time.AddDate(0, 0, -7), Valid: true}, RangeTo: now,
		})
		if err != nil {
			return err
		}
		review := model.ChatReview{ChannelUUID: thread.Uuid, From: row.RangeFrom.Time.UTC(), To: row.RangeTo.Time.UTC(), DurationHours: row.DurationHours}
		record := []audit.Entry{usecase.ChatReviewAudit(user, "created", row.Uuid, usecase.ChatReviewPayload(review))}
		if r.by != "" {
			by := s.users[r.by].ID
			row, err = s.q.DecideWorkChatReview(ctx, db.DecideWorkChatReviewParams{OrganizationID: s.org.ID, ID: row.ID, Status: model.RequestApproved, DecidedBy: by})
			if err != nil {
				return err
			}
			if _, err := s.q.RevokeWorkChatReview(ctx, db.RevokeWorkChatReviewParams{OrganizationID: s.org.ID, Uuid: row.Uuid, RevokedBy: user}); err != nil {
				return err
			}
			expires := row.ExpiresAt.Time.UTC()
			review.ExpiresAt = &expires
			payload := usecase.ChatReviewPayload(review)
			record = append(record, usecase.ChatReviewAudit(by, model.RequestApproved, row.Uuid, payload), usecase.ChatReviewAudit(user, "revoked", row.Uuid, payload))
		}
		if err := audit.Append(ctx, s.q, s.org.ID, record...); err != nil {
			return err
		}
	}
	return nil
}
