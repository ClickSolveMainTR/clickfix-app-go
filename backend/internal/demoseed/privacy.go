package demoseed

import (
	"context"
	"slices"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/jackc/pgx/v5/pgtype"
)

const demoPrivacyBody = `**Bu metin örnektir, hukuki metin yerine geçmez.**

## Hangi verileri işliyoruz

- Ad, soyad ve e-posta adresi
- Görevler, yorumlar ve dosyalar

## Haklarınız

KVKK'nın 11. maddesindeki haklarınız için bize başvurabilirsiniz.`

// demoPrivacyUnread have not read the notice yet: they get it when they open
// work management.
var demoPrivacyUnread = []string{"emre.koc", "deniz.yildiz"}

// seedPrivacyNotices publishes a notice for employees and one for customers
// and records who read them (TMS-82).
func (s *seeder) seedPrivacyNotices(ctx context.Context) error {
	publish := func(audience, title string) (int64, error) {
		n, err := s.q.CreateWorkPrivacyNotice(ctx, db.CreateWorkPrivacyNoticeParams{
			OrganizationID: s.org.ID, Audience: audience, Title: title, Body: demoPrivacyBody, PublishedBy: i8(s.users[demoUsers[0].key].ID),
		})
		return n.ID, err
	}
	notice, err := publish(model.PrivacyEmployee, "Çalışan aydınlatma metni")
	if err != nil {
		return err
	}
	for _, u := range demoUsers {
		if slices.Contains(demoPrivacyUnread, u.key) {
			continue
		}
		if _, err := s.q.CreateWorkPrivacyRead(ctx, db.CreateWorkPrivacyReadParams{OrganizationID: s.org.ID, NoticeID: notice, UserID: i8(s.users[u.key].ID)}); err != nil {
			return err
		}
	}
	if notice, err = publish(model.PrivacyCustomer, "Müşteri aydınlatma metni"); err != nil {
		return err
	}
	for _, a := range s.portalAccounts[1:] {
		if _, err := s.q.CreateWorkPrivacyRead(ctx, db.CreateWorkPrivacyReadParams{OrganizationID: s.org.ID, NoticeID: notice, ContactID: i8(a.ContactID)}); err != nil {
			return err
		}
	}
	// An export an employee asked for (TMS-84); the daily sweep carries it out.
	_, err = s.q.CreateEmployeeRequest(ctx, db.CreateEmployeeRequestParams{
		OrganizationID: s.org.ID, UserID: s.users[demoPrivacyUnread[0]].ID, ReceivedOn: pgtype.Date{Time: time.Now().UTC().AddDate(0, 0, -3), Valid: true},
		RequestedBy: i8(s.users[demoUsers[0].key].ID), Kind: "export",
	})
	return err
}
