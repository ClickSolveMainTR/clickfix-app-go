package usecase_test

import (
	"context"
	"errors"
	"testing"

	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/model"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/modules/work/usecase"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/entitlement"
	"github.com/furkanmeclis/clickfix-app-go/backend/internal/platform/orgctx"
	"github.com/google/uuid"
)

type stubEntitlements struct {
	enabled map[int64]bool
}

func (s stubEntitlements) Require(_ context.Context, org int64, key string) error {
	if key == model.Feature && s.enabled[org] {
		return nil
	}
	return &entitlement.Error{Code: entitlement.CodeFeatureRequired, Feature: key}
}

func (s stubEntitlements) CheckLimit(context.Context, int64, string, int64, int64) (entitlement.Decision, error) {
	return entitlement.Decision{}, nil
}

func (s stubEntitlements) RequireWritable(context.Context, int64) error { return nil }

func TestGateAndOverviewNilEngineFailsClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc := usecase.New(nil)
	if err := svc.Gate(ctx, 1); !errors.Is(err, entitlement.ErrDenied) {
		t.Fatalf("Gate(nil engine) = %v, want ErrDenied", err)
	}
	if _, err := svc.Overview(ctx, orgctx.Scope{ID: 1, UUID: uuid.New(), Slug: "acme"}); !errors.Is(err, entitlement.ErrDenied) {
		t.Fatalf("Overview(nil engine) = %v, want ErrDenied", err)
	}

	var nilSvc *usecase.Service
	if err := nilSvc.Gate(ctx, 1); !errors.Is(err, entitlement.ErrDenied) {
		t.Fatalf("nilSvc.Gate = %v, want ErrDenied", err)
	}
}

func TestOverviewOrganizationIsolation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	svc := usecase.New(stubEntitlements{enabled: map[int64]bool{1: true}})

	enabledScope := orgctx.Scope{ID: 1, UUID: uuid.New(), Slug: "enabled-org"}
	disabledScope := orgctx.Scope{ID: 2, UUID: uuid.New(), Slug: "disabled-org"}

	got, err := svc.Overview(ctx, enabledScope)
	if err != nil {
		t.Fatalf("enabled org Overview err = %v", err)
	}
	if got.OrganizationUUID != enabledScope.UUID || got.OrganizationSlug != "enabled-org" || got.Module != "work" || !got.Enabled {
		t.Fatalf("unexpected overview: %+v", got)
	}

	if _, err := svc.Overview(ctx, disabledScope); !errors.Is(err, entitlement.ErrDenied) {
		t.Fatalf("disabled org Overview err = %v, want ErrDenied", err)
	}
}
