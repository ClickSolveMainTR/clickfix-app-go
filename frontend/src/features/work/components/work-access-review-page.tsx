"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { useMemo, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import {
  EntityPage,
  EntitySectionCard,
  EntityTable,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { AccessReviewPerson } from "@/features/work/components/access-review-person";
import { ReviewStatus } from "@/features/work/components/access-reviews-card";
import {
  useAccessReview,
  useAccessReviewPeople,
} from "@/features/work/hooks/use-access-reviews";
import { quarterText } from "@/features/work/lib/access-review";
import type { WorkAccessReviewPerson } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

const fullName = (user: { name: string; surname: string }) =>
  `${user.name} ${user.surname}`.trim();

/** `/work/access-reviews/[uuid]`: the people of one quarterly access review (TMS-88). */
export function WorkAccessReviewPage({ uuid }: { uuid: string }) {
  const { t } = useLocale();
  const review = useAccessReview(uuid);
  const title = review.data
    ? (review.data.department?.name ?? t("work.reviews.no_department"))
    : t("work.reviews.title");
  const missing = isApiError(review.error) && review.error.isNotFound;

  return (
    <EntityPage
      title={title}
      description={
        review.data
          ? quarterText(t, review.data.period)
          : t("work.reviews.description")
      }
      permission={permissions.tenant.work.access}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        {
          label: t("work.approvals.page_title"),
          href: routes.cms.workApprovals,
        },
        { label: title },
      ]}
    >
      {review.isLoading ? <Skeleton className="h-80" /> : null}
      {missing ? (
        <ErrorState
          title={t("work.reviews.not_found")}
          description={t("work.reviews.not_found_description")}
        />
      ) : null}
      {review.isError && !missing ? (
        <ErrorState
          title={t("common.error_generic")}
          description={t("work.reviews.load_failed")}
          onRetry={() => void review.refetch()}
          retryLabel={t("common.retry")}
        />
      ) : null}
      {review.data ? <People uuid={uuid} review={review.data} /> : null}
    </EntityPage>
  );
}

function People({
  uuid,
  review,
}: {
  uuid: string;
  review: NonNullable<ReturnType<typeof useAccessReview>["data"]>;
}) {
  const { t, locale } = useLocale();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset } = listState.params;
  const query = useAccessReviewPeople(uuid, { limit, offset });
  const [opened, setOpened] = useState("");
  const person = query.data?.items.find((item) => item.user.uuid === opened);

  const columns = useMemo(
    () =>
      [
        createColumn<WorkAccessReviewPerson>({
          id: "person",
          accessorFn: (row) => fullName(row.user),
          labelKey: "work.reviews.columns.person",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row }) => (
            <span className="font-medium">{fullName(row.original.user)}</span>
          ),
        }),
        createColumn<WorkAccessReviewPerson>({
          id: "reviewed",
          accessorFn: (row) => row.reviewed_at ?? "",
          labelKey: "work.reviews.columns.reviewed",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            original.reviewed_at ? (
              <span className="text-sm">
                {original.reviewed_by
                  ? `${fullName(original.reviewed_by)}, `
                  : ""}
                {datetime(original.reviewed_at, undefined, locale)}
              </span>
            ) : (
              <Badge variant="outline">{t("work.reviews.waiting")}</Badge>
            ),
        }),
        createColumn<WorkAccessReviewPerson>({
          id: "actions",
          labelKey: "common.actions",
          enableSorting: false,
          meta: { headerClassName: "text-right" },
          cell: ({ row: { original } }) => (
            <div className="flex justify-end">
              <Button
                type="button"
                size="sm"
                variant={original.can_review ? "default" : "outline"}
                onClick={() => setOpened(original.user.uuid)}
              >
                {t(
                  original.can_review
                    ? "work.reviews.open"
                    : "work.reviews.view",
                )}
              </Button>
            </div>
          ),
        }),
      ] as ColumnDef<WorkAccessReviewPerson, unknown>[],
    [locale, t],
  );

  return (
    <div className="space-y-4">
      {review.status === "missed" ? (
        <Alert>
          <AlertDescription>{t("work.reviews.missed_note")}</AlertDescription>
        </Alert>
      ) : null}
      <EntitySectionCard
        title={t("work.reviews.people_title")}
        description={t("work.reviews.people_description")}
      >
        <dl className="mb-4 flex flex-wrap gap-x-8 gap-y-2 text-sm">
          <div>
            <dt className="text-muted-foreground text-xs">
              {t("work.reviews.columns.status")}
            </dt>
            <dd>
              <ReviewStatus review={review} />
            </dd>
          </div>
          <div>
            <dt className="text-muted-foreground text-xs">
              {t("work.reviews.columns.progress")}
            </dt>
            <dd>{`${review.reviewed_count} / ${review.people_count}`}</dd>
          </div>
          <div>
            <dt className="text-muted-foreground text-xs">
              {t("work.reviews.columns.due")}
            </dt>
            <dd>{datetime(review.due_at, undefined, locale)}</dd>
          </div>
        </dl>
        <EntityTable
          columns={columns}
          data={query.data?.items ?? []}
          getRowId={(row) => row.user.uuid}
          isLoading={query.isLoading}
          isError={query.isError}
          errorDescription={t("work.reviews.load_failed")}
          onRetry={() => void query.refetch()}
          emptyTitle={t("work.reviews.people_empty")}
          emptyDescription=""
          total={query.data?.total ?? 0}
          state={listState.tableState}
          features={{
            globalFilter: false,
            viewMode: false,
            columnFilters: false,
            rowSelection: false,
          }}
        />
      </EntitySectionCard>
      <Sheet
        open={Boolean(person)}
        onOpenChange={(next) => {
          if (!next) setOpened("");
        }}
      >
        <SheetContent className="w-full overflow-y-auto sm:max-w-3xl">
          {person ? (
            <>
              <SheetHeader className="mb-4">
                <SheetTitle>{fullName(person.user)}</SheetTitle>
                <SheetDescription>
                  {t("work.reviews.people_description")}
                </SheetDescription>
              </SheetHeader>
              <AccessReviewPerson
                key={person.user.uuid}
                review={uuid}
                person={person}
                onReviewed={() => setOpened("")}
              />
            </>
          ) : null}
        </SheetContent>
      </Sheet>
    </div>
  );
}
