package live

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/database/db"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/authz/authztest"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/rbac"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/realtime"
	"github.com/google/uuid"
)

type fakeNext struct {
	called bool
	allow  bool
	err    error
}

func (n *fakeNext) CanSubscribeChannel(context.Context, uuid.UUID, bool, string) (bool, error) {
	n.called = true
	return n.allow, n.err
}

type fakeUsers map[uuid.UUID]int64

func (u fakeUsers) GetUserByUUID(_ context.Context, id uuid.UUID) (db.User, error) {
	internalID, ok := u[id]
	if !ok {
		return db.User{}, errors.New("user not found")
	}
	return db.User{ID: internalID, Uuid: id}, nil
}

type resolverKey struct {
	orgRef string
	userID int64
}

type fakeResolver map[resolverKey]orgctx.Scope

func (r fakeResolver) Resolve(_ context.Context, orgRef string, userID int64) (orgctx.Scope, error) {
	s, ok := r[resolverKey{orgRef: orgRef, userID: userID}]
	if !ok {
		return orgctx.Scope{}, orgctx.ErrNotMember
	}
	return s, nil
}

type fakeEntitlement struct {
	enabled map[int64]bool
	err     error
}

func (e fakeEntitlement) Require(_ context.Context, orgID int64, feature string) error {
	if e.err != nil {
		return e.err
	}
	if feature == model.Feature && e.enabled[orgID] {
		return nil
	}
	return &entitlement.Error{Code: entitlement.CodeFeatureRequired, Feature: feature}
}

func (e fakeEntitlement) CheckLimit(context.Context, int64, string, int64, int64) (entitlement.Decision, error) {
	return entitlement.Decision{}, nil
}

func (e fakeEntitlement) RequireWritable(context.Context, int64) error { return nil }

type orgEntityKey struct {
	orgID int64
	id    uuid.UUID
}

type fakeProjects struct {
	ids map[orgEntityKey]int64
	err error
}

func (p fakeProjects) ProjectID(_ context.Context, orgID int64, project uuid.UUID) (int64, bool, error) {
	if p.err != nil {
		return 0, false, p.err
	}
	id, ok := p.ids[orgEntityKey{orgID: orgID, id: project}]
	return id, ok, nil
}

type fakeTasks struct {
	projectIDs map[orgEntityKey]int64
	err        error
}

func (t fakeTasks) TaskObjects(_ context.Context, orgID int64, task uuid.UUID) ([]authz.Object, error) {
	if t.err != nil {
		return nil, t.err
	}
	id, ok := t.projectIDs[orgEntityKey{orgID: orgID, id: task}]
	if !ok {
		return nil, nil
	}
	return []authz.Object{{Type: authz.TypeProject, ID: id}}, nil
}

type fakeChannels struct {
	scopes map[orgEntityKey]ChannelScope
	err    error
}

func (c fakeChannels) ChannelScope(_ context.Context, orgID int64, channel uuid.UUID) (ChannelScope, bool, error) {
	if c.err != nil {
		return ChannelScope{}, false, c.err
	}
	s, ok := c.scopes[orgEntityKey{orgID: orgID, id: channel}]
	return s, ok, nil
}

type memberChecker struct {
	base    authz.Checker
	members map[authz.Object]map[int64]bool
}

func (m memberChecker) Check(ctx context.Context, orgID int64, subject authz.Subject, relation string, object authz.Object) (bool, error) {
	return m.base.Check(ctx, orgID, subject, relation, object)
}

func (m memberChecker) SubjectLabels(_ context.Context, _ int64, subject authz.Subject) ([]string, error) {
	if subject != authz.User(subject.ID) {
		return nil, fmt.Errorf("%w: cannot ask about %+v", authz.ErrInvalid, subject)
	}
	var out []string
	for obj, users := range m.members {
		if users[subject.ID] {
			out = append(out, fmt.Sprintf("%s:%d#%s", obj.Type, obj.ID, authz.Member))
		}
	}
	return out, nil
}

func (m memberChecker) CheckUntil(ctx context.Context, orgID int64, subject authz.Subject, relation string, object authz.Object, until time.Time) (bool, error) {
	return m.base.CheckUntil(ctx, orgID, subject, relation, object, until)
}

func (m memberChecker) ListObjects(ctx context.Context, orgID int64, subject authz.Subject, relation, objectType string) ([]int64, error) {
	return m.base.ListObjects(ctx, orgID, subject, relation, objectType)
}

type errChecker struct{ err error }

func (c errChecker) Check(context.Context, int64, authz.Subject, string, authz.Object) (bool, error) {
	return false, c.err
}

func (c errChecker) CheckUntil(context.Context, int64, authz.Subject, string, authz.Object, time.Time) (bool, error) {
	return false, c.err
}

func (c errChecker) ListObjects(context.Context, int64, authz.Subject, string, string) ([]int64, error) {
	return nil, c.err
}

func TestAuthorizerCanSubscribeChannel(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	org1UUID, org2UUID := uuid.New(), uuid.New()
	const org1ID, org2ID int64 = 10, 20

	viewerUUID, noAccessUUID, noPermUUID, nonMemberUUID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	const viewerID, noAccessID, noPermID, nonMemberID int64 = 101, 102, 103, 104

	projUUID, unknownProjUUID := uuid.New(), uuid.New()
	const projID, deptID, teamID int64 = 500, 600, 700
	taskUUID, projChatUUID, deptChatUUID, teamChatUUID, unknownChatUUID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()

	checker := memberChecker{
		base: authztest.New(),
		members: map[authz.Object]map[int64]bool{
			{Type: authz.TypeDepartment, ID: deptID}: {viewerID: true},
			{Type: authz.TypeTeam, ID: teamID}:       {viewerID: true},
		},
	}
	if err := checker.base.(*authztest.Fake).Write(ctx, nil, org1ID, []authz.Tuple{
		{Object: authz.Object{Type: authz.TypeProject, ID: projID}, Relation: authz.Viewer, Subject: authz.User(viewerID)},
	}, nil); err != nil {
		t.Fatalf("seed checker: %v", err)
	}

	users := fakeUsers{
		viewerUUID:    viewerID,
		noAccessUUID:  noAccessID,
		noPermUUID:    noPermID,
		nonMemberUUID: nonMemberID,
	}
	resolver := fakeResolver{
		{orgRef: org1UUID.String(), userID: viewerID}:   {ID: org1ID, UUID: org1UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
		{orgRef: org1UUID.String(), userID: noAccessID}: {ID: org1ID, UUID: org1UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
		{orgRef: org1UUID.String(), userID: noPermID}:   {ID: org1ID, UUID: org1UUID, Permissions: []string{}},
		{orgRef: org2UUID.String(), userID: viewerID}:   {ID: org2ID, UUID: org2UUID, Permissions: []string{rbac.PermTenantWorkAccess}},
	}
	projects := fakeProjects{ids: map[orgEntityKey]int64{{orgID: org1ID, id: projUUID}: projID}}
	tasks := fakeTasks{projectIDs: map[orgEntityKey]int64{{orgID: org1ID, id: taskUUID}: projID}}
	channels := fakeChannels{scopes: map[orgEntityKey]ChannelScope{
		{orgID: org1ID, id: projChatUUID}: {ObjectType: authz.TypeProject, ObjectID: projID, Relation: authz.CanView},
		{orgID: org1ID, id: deptChatUUID}: {ObjectType: authz.TypeDepartment, ObjectID: deptID, Relation: authz.Member},
		{orgID: org1ID, id: teamChatUUID}: {ObjectType: authz.TypeTeam, ObjectID: teamID, Relation: authz.Member},
	}}
	workOn := usecase.New(fakeEntitlement{enabled: map[int64]bool{org1ID: true, org2ID: true}})
	workOff := usecase.New(fakeEntitlement{enabled: map[int64]bool{}})

	base := Authorizer{
		Resolver: resolver,
		Queries:  users,
		Work:     workOn,
		Checker:  checker,
		Projects: projects,
		Tasks:    tasks,
		Channels: channels,
	}

	checkerBoom := errors.New("checker failed")

	tests := []struct {
		name         string
		authz        func(next realtime.ChannelAuthorizer) Authorizer
		userUUID     uuid.UUID
		isSuperAdmin bool
		channel      string
		wantOK       bool
		wantErr      error
		wantNext     bool
	}{
		{
			name:     "allowed viewer on project",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  realtime.WorkProjectChannel(org1UUID, projUUID),
			wantOK:   true,
		},
		{
			name:     "allowed viewer on task",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  realtime.WorkTaskChannel(org1UUID, taskUUID),
			wantOK:   true,
		},
		{
			name:     "user without project access",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: noAccessUUID,
			channel:  realtime.WorkProjectChannel(org1UUID, projUUID),
			wantOK:   false,
		},
		{
			name:         "super admin without project access is denied",
			authz:        func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID:     noAccessUUID,
			isSuperAdmin: true,
			channel:      realtime.WorkProjectChannel(org1UUID, projUUID),
			wantOK:       false,
		},
		{
			name:     "other organization",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  realtime.WorkProjectChannel(org2UUID, projUUID),
			wantOK:   false,
		},
		{
			name:     "not a member",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: nonMemberUUID,
			channel:  realtime.WorkProjectChannel(org1UUID, projUUID),
			wantOK:   false,
		},
		{
			name:     "missing permission",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: noPermUUID,
			channel:  realtime.WorkProjectChannel(org1UUID, projUUID),
			wantOK:   false,
		},
		{
			name: "module off",
			authz: func(next realtime.ChannelAuthorizer) Authorizer {
				a := base
				a.Next = next
				a.Work = workOff
				return a
			},
			userUUID: viewerUUID,
			channel:  realtime.WorkProjectChannel(org1UUID, projUUID),
			wantOK:   false,
		},
		{
			name:     "unknown project",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  realtime.WorkProjectChannel(org1UUID, unknownProjUUID),
			wantOK:   false,
		},
		{
			name: "nil project resolver",
			authz: func(next realtime.ChannelAuthorizer) Authorizer {
				a := base
				a.Next = next
				a.Projects = nil
				return a
			},
			userUUID: viewerUUID,
			channel:  realtime.WorkProjectChannel(org1UUID, projUUID),
			wantOK:   false,
		},
		{
			name: "nil org resolver",
			authz: func(next realtime.ChannelAuthorizer) Authorizer {
				a := base
				a.Next = next
				a.Resolver = nil
				return a
			},
			userUUID: viewerUUID,
			channel:  realtime.WorkProjectChannel(org1UUID, projUUID),
			wantOK:   false,
		},
		{
			name: "checker error",
			authz: func(next realtime.ChannelAuthorizer) Authorizer {
				a := base
				a.Next = next
				a.Checker = errChecker{err: checkerBoom}
				return a
			},
			userUUID: viewerUUID,
			channel:  realtime.WorkProjectChannel(org1UUID, projUUID),
			wantOK:   false,
			wantErr:  checkerBoom,
		},
		{
			name:     "allowed viewer on project chat channel",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  realtime.WorkChatChannel(org1UUID, projChatUUID),
			wantOK:   true,
		},
		{
			name:     "allowed member on department chat channel",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  realtime.WorkChatChannel(org1UUID, deptChatUUID),
			wantOK:   true,
		},
		{
			name:     "allowed member on team chat channel",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  realtime.WorkChatChannel(org1UUID, teamChatUUID),
			wantOK:   true,
		},
		{
			name:     "non-member denied on chat channel",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: noAccessUUID,
			channel:  realtime.WorkChatChannel(org1UUID, deptChatUUID),
			wantOK:   false,
		},
		{
			name:         "super admin without membership denied on chat channel",
			authz:        func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID:     noAccessUUID,
			isSuperAdmin: true,
			channel:      realtime.WorkChatChannel(org1UUID, teamChatUUID),
			wantOK:       false,
		},
		{
			name:     "unknown chat channel denied",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  realtime.WorkChatChannel(org1UUID, unknownChatUUID),
			wantOK:   false,
		},
		{
			name: "nil channel resolver denied",
			authz: func(next realtime.ChannelAuthorizer) Authorizer {
				a := base
				a.Next = next
				a.Channels = nil
				return a
			},
			userUUID: viewerUUID,
			channel:  realtime.WorkChatChannel(org1UUID, deptChatUUID),
			wantOK:   false,
		},
		{
			name:     "malformed work channel never goes to next",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  "work:bad",
			wantOK:   false,
		},
		{
			name:     "non work channel goes to next",
			authz:    func(next realtime.ChannelAuthorizer) Authorizer { a := base; a.Next = next; return a },
			userUUID: viewerUUID,
			channel:  realtime.OrgChannel(org1UUID),
			wantOK:   true,
			wantNext: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			next := &fakeNext{allow: true}
			a := tc.authz(next)
			ok, err := a.CanSubscribeChannel(ctx, tc.userUUID, tc.isSuperAdmin, tc.channel)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if next.called != tc.wantNext {
				t.Fatalf("next.called = %v, want %v", next.called, tc.wantNext)
			}
		})
	}
}
