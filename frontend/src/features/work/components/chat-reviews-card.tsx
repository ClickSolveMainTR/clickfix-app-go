"use client";

import type { ColumnDef } from "@tanstack/react-table";
import Link from "next/link";
import { useMemo, useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import {
  EntitySectionCard,
  EntityTable,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import {
  ChatReviewRequestDialog,
  RejectChatReviewDialog,
} from "@/features/work/components/chat-review-dialogs";
import {
  useApproveChatReview,
  useCancelChatReview,
  useChatReviews,
  useRevokeChatReview,
} from "@/features/work/hooks/use-chat-reviews";
import type { ChatReviewBox } from "@/features/work/services/chat-reviews.service";
import type { WorkChatReview } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const ALL = "all";
const STATUS_VARIANT = {
  pending: "warning",
  approved: "success",
  rejected: "danger",
  cancelled: "outline",
} as const;
type Status = WorkChatReview["status"];
type Action = "approve" | "reject" | "cancel" | "revoke";

function actionsOf(review: WorkChatReview, deciding: boolean): Action[] {
  if (review.status === "pending") {
    return deciding ? ["reject", "approve"] : ["cancel"];
  }
  return review.open ? ["revoke"] : [];
}

/** Reviews of work channels (TMS-64): the caller's own, or those to decide on. */
export function ChatReviewsCard({ box }: { box: ChatReviewBox }) {
  const { t, locale } = useLocale();
  const { can } = usePermission();
  const allowed = can(permissions.tenant.work.chatReview);
  const deciding = box === "to_decide";
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset } = listState.params;
  const [status, setStatus] = useState<Status | typeof ALL>(
    deciding ? "pending" : ALL,
  );
  const query = useChatReviews(
    { box, status: status === ALL ? undefined : status, limit, offset },
    allowed,
  );
  const mutations = {
    approve: useApproveChatReview(),
    cancel: useCancelChatReview(),
    revoke: useRevokeChatReview(),
  };
  const [asking, setAsking] = useState(false);
  const [open, setOpen] = useState<{
    action: Action;
    review: WorkChatReview;
  } | null>(null);
  const close = () => setOpen(null);
  const confirming = open && open.action !== "reject" ? open.action : null;

  const columns = useMemo(
    () =>
      [
        createColumn<WorkChatReview>({
          id: "request",
          accessorFn: (row) => row.reason,
          labelKey: deciding
            ? "work.approvals.columns.person"
            : "work.approvals.reason",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <div className="min-w-0">
              {deciding ? (
                <p className="text-sm font-medium">
                  {`${original.user.name} ${original.user.surname}`.trim()}
                </p>
              ) : null}
              <p className="text-sm font-normal break-words whitespace-normal">
                {original.reason}
              </p>
              <p className="text-muted-foreground text-xs font-normal">
                {datetime(original.created_at, undefined, locale)}
              </p>
            </div>
          ),
        }),
        createColumn<WorkChatReview>({
          id: "channel",
          accessorFn: (row) => row.channel?.title ?? "",
          labelKey: "work.chat_reviews.channel",
          enableSorting: false,
          cell: ({ row: { original } }) =>
            original.channel ? (
              <div>
                <p className="font-medium">{original.channel.title}</p>
                <p className="text-muted-foreground text-xs">
                  {t(`work.chat_reviews.scopes.${original.channel.scope}`)}
                </p>
              </div>
            ) : (
              <span className="text-muted-foreground">
                {t("work.chat_reviews.channel_hidden")}
              </span>
            ),
        }),
        createColumn<WorkChatReview>({
          id: "range",
          accessorFn: (row) => row.from,
          labelKey: "work.chat_reviews.columns.range",
          enableSorting: false,
          cell: ({ row: { original } }) => (
            <div className="text-sm">
              <p>{datetime(original.from, undefined, locale)}</p>
              <p>{datetime(original.to, undefined, locale)}</p>
              <p className="text-muted-foreground text-xs">
                {t("work.chat_reviews.access_hours", {
                  count: original.duration_hours,
                })}
              </p>
            </div>
          ),
        }),
        createColumn<WorkChatReview>({
          accessorKey: "status",
          labelKey: "work.approvals.columns.status",
          enableSorting: false,
          cell: ({ row: { original } }) => (
            <div className="space-y-1">
              <Badge variant={STATUS_VARIANT[original.status]}>
                {t(`work.approvals.statuses.${original.status}`)}
              </Badge>
              {original.expires_at ? (
                <p className="text-muted-foreground text-xs">
                  {original.open
                    ? t("work.chat_reviews.open_until", {
                        date: datetime(original.expires_at, undefined, locale),
                      })
                    : t("work.chat_reviews.ended")}
                </p>
              ) : null}
              {original.decision_reason ? (
                <p className="text-muted-foreground text-xs break-words whitespace-normal">
                  {original.decision_reason}
                </p>
              ) : null}
            </div>
          ),
        }),
        createColumn<WorkChatReview>({
          id: "actions",
          labelKey: "common.actions",
          enableSorting: false,
          meta: { headerClassName: "text-right" },
          cell: ({ row: { original } }) => (
            <div className="flex flex-wrap justify-end gap-2">
              {actionsOf(original, deciding).map((action) => (
                <Button
                  key={action}
                  type="button"
                  size="sm"
                  variant={action === "approve" ? "default" : "outline"}
                  onClick={() => setOpen({ action, review: original })}
                >
                  {action === "revoke"
                    ? t("work.chat_reviews.revoke")
                    : t(`work.approvals.${action}`)}
                </Button>
              ))}
              {!deciding && original.open ? (
                <Button asChild size="sm">
                  <Link href={routes.cms.workChatReview(original.uuid)}>
                    {t("work.chat_reviews.read")}
                  </Link>
                </Button>
              ) : null}
            </div>
          ),
        }),
      ] as ColumnDef<WorkChatReview, unknown>[],
    [deciding, locale, t],
  );

  if (!allowed) return null;
  return (
    <EntitySectionCard
      title={t("work.chat_reviews.title")}
      description={t(`work.chat_reviews.${box}_description`)}
      actions={
        deciding ? undefined : (
          <Button type="button" size="sm" onClick={() => setAsking(true)}>
            {t("work.chat_reviews.ask")}
          </Button>
        )
      }
    >
      <EntityTable
        columns={columns}
        data={query.data?.items ?? []}
        getRowId={(row) => row.uuid}
        isLoading={query.isLoading}
        isError={query.isError}
        errorDescription={t("work.approvals.load_failed")}
        onRetry={() => void query.refetch()}
        emptyTitle={t(
          deciding && status === "pending"
            ? "work.approvals.empty_to_decide"
            : "work.approvals.empty",
        )}
        emptyDescription=""
        total={query.data?.total ?? 0}
        state={listState.tableState}
        features={{
          globalFilter: false,
          viewMode: false,
          columnFilters: false,
          rowSelection: false,
        }}
        toolbarExtra={
          <Select
            value={status}
            onValueChange={(next) => {
              setStatus(next as Status | typeof ALL);
              listState.setPagination((prev) => ({ ...prev, pageIndex: 0 }));
            }}
          >
            <SelectTrigger
              className="h-8 w-auto"
              aria-label={t("work.approvals.columns.status")}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>
                {t("work.approvals.all_statuses")}
              </SelectItem>
              {(Object.keys(STATUS_VARIANT) as Status[]).map((value) => (
                <SelectItem key={value} value={value}>
                  {t(`work.approvals.statuses.${value}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        }
      />
      {asking ? (
        <ChatReviewRequestDialog onClose={() => setAsking(false)} />
      ) : null}
      {open?.action === "reject" ? (
        <RejectChatReviewDialog review={open.review} onClose={close} />
      ) : null}
      {open && confirming ? (
        <ConfirmDialog
          open
          title={t(`work.chat_reviews.confirm.${confirming}_title`)}
          description={t(`work.chat_reviews.confirm.${confirming}`, {
            name: `${open.review.user.name} ${open.review.user.surname}`.trim(),
            channel: open.review.channel?.title ?? "",
            count: open.review.duration_hours,
          })}
          confirmLabel={
            confirming === "revoke"
              ? t("work.chat_reviews.revoke")
              : t(`work.approvals.${confirming}`)
          }
          isPending={mutations[confirming].isPending}
          onCancel={close}
          onConfirm={() =>
            mutations[confirming].mutate(open.review.uuid, {
              onSettled: close,
            })
          }
        />
      ) : null}
    </EntitySectionCard>
  );
}
