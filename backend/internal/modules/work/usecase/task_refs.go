package usecase

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
)

// Project keys are 2-10 characters (chk_work_projects_key).
var taskCodePattern = regexp.MustCompile(`^([A-Z][A-Z0-9]{1,9})-([1-9][0-9]{0,8})$`)

// Refs finds tasks by their codes (TMS-36), for the links in texts. A code
// without a task and one of a task the user does not see are left out alike.
func (s *Tasks) Refs(ctx context.Context, org, user int64, codes []string) ([]model.TaskRef, error) {
	if n := len(codes); n == 0 || n > model.MaxTaskCodes {
		return nil, invalid("codes", "invalid", fmt.Sprintf("1-%d codes", model.MaxTaskCodes))
	}
	arg, seen := db.ListWorkTasksByCodeParams{OrganizationID: org}, map[string]bool{}
	for _, code := range codes {
		code = strings.ToUpper(code)
		m := taskCodePattern.FindStringSubmatch(code)
		if m == nil {
			return nil, invalid("codes", "invalid", "codes look like MOB-123")
		}
		if seen[code] {
			continue
		}
		seen[code] = true
		number, err := strconv.ParseInt(m[2], 10, 64)
		if err != nil {
			return nil, err
		}
		arg.Keys, arg.Numbers = append(arg.Keys, m[1]), append(arg.Numbers, number)
	}
	rows, err := s.projects.q.ListWorkTasksByCode(ctx, arg)
	if err != nil {
		return nil, err
	}
	out, projects := []model.TaskRef{}, map[int64]bool{}
	for _, r := range rows {
		ok, known := projects[r.ProjectID]
		if !known {
			if ok, err = seesAny(ctx, s.projects.check, org, user, object(r.ProjectID)); err != nil {
				return nil, err
			}
			projects[r.ProjectID] = ok
		}
		if !ok { // it may be dispatched to a department of theirs
			if ok, err = seesAny(ctx, s.projects.check, org, user, authz.Object{Type: authz.TypeTask, ID: r.ID}); err != nil {
				return nil, err
			}
		}
		if ok {
			out = append(out, model.TaskRef{UUID: r.Uuid, Code: taskCode(r.ProjectKey, r.Number), Title: r.Title})
		}
	}
	return out, nil
}
