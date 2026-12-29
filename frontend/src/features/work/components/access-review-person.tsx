"use client";

import { Info, TriangleAlert } from "lucide-react";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntityTable, useServerListState } from "@/components/entity";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { permissions } from "@/config/permissions";
import { useProjectAccessColumns } from "@/features/work/components/project-access-columns";
import {
  useAccessReviewGrants,
  useAccessReviewProjects,
  useReviewPerson,
  useRevokeGrant,
} from "@/features/work/hooks/use-access-reviews";
import { grantText } from "@/features/work/lib/access-review";
import type {
  WorkAccessGrant,
  WorkAccessReviewPerson,
} from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useAuth } from "@/providers/auth-provider";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

/** What one person of a review can see, taking it away, and marking them as reviewed (TMS-88). */
export function AccessReviewPerson({
  review,
  person,
  onReviewed,
}: {
  review: string;
  person: WorkAccessReviewPerson;
  onReviewed: () => void;
}) {
  const { t, locale } = useLocale();
  const { user } = useAuth();
  const { can } = usePermission();
  const id = person.user.uuid;
  const name = `${person.user.name} ${person.user.surname}`.trim();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset, q } = listState.params;
  const projects = useAccessReviewProjects(review, id, { limit, offset, q });
  const grants = useAccessReviewGrants(review, id);
  const columns = useProjectAccessColumns();
  const mark = useReviewPerson(review);
  const revoke = useRevokeGrant(id);
  const [revoking, setRevoking] = useState<WorkAccessGrant | null>(null);
  const text = (grant: WorkAccessGrant) =>
    grantText(t, grant, (value) => datetime(value, undefined, locale));

  return (
    <div className="space-y-6">
      {projects.data && !projects.data.has_module_access ? (
        <Alert>
          <TriangleAlert />
          <AlertDescription>{t("work.access.no_module")}</AlertDescription>
        </Alert>
      ) : null}
      <section className="space-y-2">
        <h3 className="text-sm font-semibold">
          {t("work.reviews.grants_title")}
        </h3>
        {grants.isLoading ? <Skeleton className="h-16" /> : null}
        {grants.isError ? (
          <ErrorState
            title={t("common.error_generic")}
            description={t("work.access.load_failed")}
            onRetry={() => void grants.refetch()}
            retryLabel={t("common.retry")}
          />
        ) : null}
        {grants.data?.items.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {t("work.reviews.grants_empty")}
          </p>
        ) : null}
        {grants.data?.items.length ? (
          <ul className="divide-y rounded-md border">
            {grants.data.items.map((grant) => (
              <li
                key={`${grant.scope.type}-${grant.scope.uuid}-${grant.custom_role?.uuid ?? grant.role}`}
                className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm"
              >
                <span className="min-w-0 break-words">{text(grant)}</span>
                {grant.can_revoke ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => setRevoking(grant)}
                  >
                    {t("work.reviews.revoke")}
                  </Button>
                ) : (
                  <span className="text-muted-foreground text-xs">
                    {t("work.reviews.cannot_revoke")}
                  </span>
                )}
              </li>
            ))}
          </ul>
        ) : null}
        <p className="text-muted-foreground text-xs">
          {t("work.reviews.grants_hint")}
        </p>
      </section>
      <section className="space-y-2">
        <h3 className="text-sm font-semibold">
          {t("work.reviews.projects_title")}
        </h3>
        <EntityTable
          columns={columns}
          data={projects.data?.items ?? []}
          getRowId={(row) => row.project.uuid}
          isLoading={projects.isLoading}
          isError={projects.isError}
          errorDescription={t("work.access.load_failed")}
          onRetry={() => void projects.refetch()}
          emptyTitle={t(
            q ? "work.access.empty_filtered" : "work.reviews.projects_empty",
          )}
          emptyDescription=""
          total={projects.data?.total ?? 0}
          state={listState.tableState}
          features={{
            viewMode: false,
            columnFilters: false,
            rowSelection: false,
          }}
        />
        <p className="text-muted-foreground flex items-start gap-2 text-xs">
          <Info className="size-4 shrink-0" aria-hidden />
          {t(
            can(permissions.tenant.work.admin)
              ? "work.reviews.limits_admin"
              : "work.reviews.limits_manager",
          )}
        </p>
      </section>
      {person.can_review ? (
        <Button
          type="button"
          disabled={mark.isPending || !grants.data || !projects.data}
          onClick={() => mark.mutate(id, { onSuccess: onReviewed })}
        >
          {t("work.reviews.mark")}
        </Button>
      ) : null}
      {!person.can_review && !person.reviewed_at && id === user?.uuid ? (
        <p className="text-muted-foreground text-sm">
          {t("work.reviews.self_note")}
        </p>
      ) : null}
      <ConfirmDialog
        open={Boolean(revoking)}
        title={t("work.reviews.revoke_title")}
        description={
          revoking
            ? t("work.reviews.revoke_description", {
                name,
                grant: text(revoking),
              })
            : undefined
        }
        confirmLabel={t("work.reviews.revoke")}
        variant="destructive"
        isPending={revoke.isPending}
        onCancel={() => setRevoking(null)}
        onConfirm={() =>
          revoking &&
          revoke.mutate(revoking, { onSettled: () => setRevoking(null) })
        }
      />
    </div>
  );
}
