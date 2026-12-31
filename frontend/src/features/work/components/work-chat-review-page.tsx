"use client";

import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage, EntitySectionCard } from "@/components/entity";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { MessageFiles, openSignedFile } from "@/features/team-chat";
import {
  useChatReview,
  useChatReviewMessages,
  useRevokeChatReview,
} from "@/features/work/hooks/use-chat-reviews";
import { chatReviewsService } from "@/features/work/services/chat-reviews.service";
import type { WorkChatReview } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { datetime } from "@/lib/utils/format";
import { useAuth } from "@/providers/auth-provider";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const PAGE_SIZE = 50;

/** `/work/chat-reviews/[uuid]`: the messages of an open chat review, read-only (TMS-64). */
export function WorkChatReviewPage({ uuid }: { uuid: string }) {
  const { t } = useLocale();
  const { user } = useAuth();
  const review = useChatReview(uuid);
  const title = review.data?.channel?.title ?? t("work.chat_reviews.title");
  const missing = isApiError(review.error) && review.error.isNotFound;
  const readable = review.data?.open && review.data.user.uuid === user?.uuid;

  return (
    <EntityPage
      title={title}
      description={t("work.chat_reviews.page_description")}
      permission={permissions.tenant.work.chatReview}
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
          href: `${routes.cms.workApprovals}?tab=mine`,
        },
        { label: title },
      ]}
    >
      {review.isLoading ? <Skeleton className="h-80" /> : null}
      {missing ? (
        <ErrorState
          title={t("work.chat_reviews.not_found")}
          description={t("work.chat_reviews.not_found_description")}
        />
      ) : null}
      {review.isError && !missing ? (
        <ErrorState
          title={t("common.error_generic")}
          description={t("work.approvals.load_failed")}
          onRetry={() => void review.refetch()}
          retryLabel={t("common.retry")}
        />
      ) : null}
      {review.data && !readable ? (
        <ErrorState
          title={t("work.chat_reviews.closed")}
          description={t("work.chat_reviews.closed_description")}
        />
      ) : null}
      {review.data && readable ? <Messages review={review.data} /> : null}
    </EntityPage>
  );
}

function Messages({ review }: { review: WorkChatReview }) {
  const { t, locale } = useLocale();
  const slug = useActiveOrganization().active?.slug ?? "";
  const [page, setPage] = useState(0);
  const query = useChatReviewMessages(
    review.uuid,
    { limit: PAGE_SIZE, offset: page * PAGE_SIZE },
    review.open,
  );
  const revoke = useRevokeChatReview();
  const [confirmRevoke, setConfirmRevoke] = useState(false);
  const items = query.data?.items ?? [];
  const pages = Math.max(1, Math.ceil((query.data?.total ?? 0) / PAGE_SIZE));
  const failed = (error: unknown) =>
    appToast.error(
      isApiError(error) ? error.message : t("common.error_generic"),
    );

  return (
    <div className="space-y-4">
      <Alert>
        <AlertDescription>
          {t("work.chat_reviews.recorded_note")}
        </AlertDescription>
      </Alert>
      <EntitySectionCard
        title={t("work.chat_reviews.messages")}
        description={t("work.chat_reviews.range_text", {
          from: datetime(review.from, undefined, locale),
          to: datetime(review.to, undefined, locale),
        })}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            {review.expires_at ? (
              <Badge variant="outline">
                {t("work.chat_reviews.open_until", {
                  date: datetime(review.expires_at, undefined, locale),
                })}
              </Badge>
            ) : null}
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={revoke.isPending}
              onClick={() => setConfirmRevoke(true)}
            >
              {t("work.chat_reviews.revoke")}
            </Button>
          </div>
        }
      >
        {query.isLoading ? <Skeleton className="h-60" /> : null}
        {query.isError ? (
          <ErrorState
            title={t("common.error_generic")}
            description={t("work.chat_reviews.load_failed")}
            onRetry={() => void query.refetch()}
            retryLabel={t("common.retry")}
          />
        ) : null}
        {query.data && !items.length ? (
          <p className="text-muted-foreground text-sm">
            {t("work.chat_reviews.no_messages")}
          </p>
        ) : null}
        <ol className="divide-y">
          {items.map((message) => {
            const parent = items.find(
              (item) => item.uuid === message.parent_uuid,
            );
            return (
              <li key={message.uuid} className="space-y-1 py-3">
                <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
                  <span className="font-medium">
                    {`${message.sender.name} ${message.sender.surname}`.trim()}
                  </span>
                  <time
                    dateTime={message.created_at}
                    className="text-muted-foreground text-xs"
                  >
                    {datetime(message.created_at, undefined, locale)}
                  </time>
                  {message.is_ai ? (
                    <Badge variant="outline">{t("work.chat_reviews.ai")}</Badge>
                  ) : null}
                  {message.edited_at && !message.deleted_at ? (
                    <span className="text-muted-foreground text-xs">
                      {t("work.chat_reviews.edited")}
                    </span>
                  ) : null}
                </p>
                {message.parent_uuid ? (
                  <p className="text-muted-foreground truncate border-l-2 pl-2 text-xs">
                    {parent?.body
                      ? t("work.chat_reviews.reply_to", { text: parent.body })
                      : t("work.chat_reviews.reply")}
                  </p>
                ) : null}
                {message.deleted_at ? (
                  <p className="text-muted-foreground text-sm italic">
                    {t("work.chat_reviews.deleted")}
                  </p>
                ) : (
                  <p className="text-sm break-words whitespace-pre-wrap">
                    {message.body}
                  </p>
                )}
                <MessageFiles
                  files={message.files}
                  onOpen={(file) =>
                    void openSignedFile(() =>
                      chatReviewsService.fileUrl(
                        slug,
                        review.uuid,
                        message.uuid,
                        file,
                      ),
                    ).catch(failed)
                  }
                />
              </li>
            );
          })}
        </ol>
        {pages > 1 ? (
          <div className="flex items-center justify-end gap-2 pt-3">
            <span className="text-muted-foreground text-sm">
              {t("work.chat_reviews.page", { page: page + 1, count: pages })}
            </span>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={page === 0 || query.isFetching}
              onClick={() => setPage(page - 1)}
            >
              {t("table.go_prev")}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={page + 1 >= pages || query.isFetching}
              onClick={() => setPage(page + 1)}
            >
              {t("table.go_next")}
            </Button>
          </div>
        ) : null}
      </EntitySectionCard>
      <ConfirmDialog
        open={confirmRevoke}
        title={t("work.chat_reviews.revoke_confirm_title")}
        description={t("work.chat_reviews.revoke_confirm_description")}
        confirmLabel={t("work.chat_reviews.revoke")}
        variant="destructive"
        isPending={revoke.isPending}
        onCancel={() => setConfirmRevoke(false)}
        onConfirm={() =>
          revoke.mutate(review.uuid, {
            onSettled: () => setConfirmRevoke(false),
          })
        }
      />
    </div>
  );
}
