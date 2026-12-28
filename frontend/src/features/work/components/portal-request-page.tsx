"use client";

import { ArrowLeft, Paperclip } from "lucide-react";
import Link from "next/link";
import { useEffect, useRef } from "react";

import { ErrorState } from "@/components/common/error-state";
import { PageLoader } from "@/components/common/loading";
import { Button } from "@/components/ui/button";
import { routes } from "@/config/routes";
import { MessageContent } from "@/features/inbox/components/message-content";
import { PortalComposer } from "@/features/work/components/portal-composer";
import { ItemChip } from "@/features/work/components/task-parts";
import {
  useOpenPortalFile,
  usePortal,
  usePortalMessages,
  usePortalReply,
  usePortalRequest,
} from "@/features/work/hooks/use-portal";
import { portalErrorKey } from "@/features/work/lib/portal-errors";
import type { WorkPortalMessage } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { datetime, fileSize } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

function MessageItem({
  message,
  onOpen,
}: {
  message: WorkPortalMessage;
  onOpen: (file: string) => void;
}) {
  const { t, locale } = useLocale();
  const { me } = usePortal();
  const support = message.sender === "support";
  return (
    <li
      className={cn(
        "max-w-[88%] rounded-lg border px-4 py-3 sm:max-w-[80%]",
        support ? "bg-background self-start" : "bg-muted self-end",
      )}
    >
      <p className="text-muted-foreground mb-1 text-xs">
        <span className="text-foreground font-medium">
          {support ? me.organization.name : message.sender_name}
        </span>
        {` · ${datetime(message.created_at, undefined, locale)}`}
        {message.edited_at ? ` · ${t("work.portal.edited")}` : ""}
      </p>
      {message.content ? (
        <div className="text-sm break-words">
          {support ? (
            <MessageContent text={message.content} />
          ) : (
            <p className="whitespace-pre-wrap">{message.content}</p>
          )}
        </div>
      ) : null}
      {message.attachments.length ? (
        <ul className="mt-2 grid gap-1">
          {message.attachments.map((file) => (
            <li key={file.uuid} className="flex min-w-0 items-center gap-2">
              <Paperclip className="text-muted-foreground size-4 shrink-0" />
              <Button
                type="button"
                variant="link"
                className="h-auto min-w-0 shrink justify-start p-0"
                onClick={() => onOpen(file.uuid)}
              >
                <span className="truncate">{file.filename}</span>
              </Button>
              <span className="text-muted-foreground shrink-0 text-xs">
                {fileSize(file.size_bytes)}
              </span>
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  );
}

function Thread({ uuid }: { uuid: string }) {
  const { t } = useLocale();
  const query = usePortalMessages(uuid);
  const open = useOpenPortalFile(uuid);
  const end = useRef<HTMLDivElement>(null);
  const newest = query.data?.pages[0]?.items[0]?.uuid;
  // On opening the request and with each new message, not with older ones.
  useEffect(() => {
    if (newest) end.current?.scrollIntoView({ block: "nearest" });
  }, [newest]);

  if (query.isPending) return <PageLoader label={t("common.loading")} />;
  if (!query.data) {
    return (
      <ErrorState
        title={t("work.portal.messages_failed")}
        description={t(portalErrorKey(query.error))}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  // Newest first in pages that move with each new message.
  const messages = [
    ...new Map(
      query.data.pages.flatMap(({ items }) =>
        items.map((item) => [item.uuid, item] as const),
      ),
    ).values(),
  ].reverse();

  return (
    <>
      {query.hasNextPage ? (
        <Button
          type="button"
          variant="outline"
          className="w-full"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {t("work.portal.older")}
        </Button>
      ) : null}
      <ol
        className="flex flex-col gap-3"
        role="log"
        aria-label={t("work.portal.messages")}
      >
        {messages.map((message) => (
          <MessageItem
            key={message.uuid}
            message={message}
            onOpen={(file) =>
              open.mutate(file, {
                onError: (error) => appToast.error(t(portalErrorKey(error))),
              })
            }
          />
        ))}
      </ol>
      <div ref={end} />
    </>
  );
}

/** One request: what was written, the team's answers and a new message. */
export function PortalRequestPage({ uuid }: { uuid: string }) {
  const { t, locale } = useLocale();
  const { organization } = usePortal();
  const query = usePortalRequest(uuid);
  const reply = usePortalReply(uuid);
  const request = query.data;
  const missing = isApiError(query.error) && query.error.isNotFound;

  if (query.isPending) return <PageLoader label={t("common.loading")} />;
  if (!request || missing) {
    return (
      <ErrorState
        title={t(
          missing ? "work.portal.missing_title" : "common.error_generic",
        )}
        description={t(portalErrorKey(query.error))}
        onRetry={missing ? undefined : () => void query.refetch()}
        retryLabel={t("common.retry")}
        action={
          <Button asChild variant="outline">
            <Link href={routes.portal.home(organization)}>
              {t("work.portal.requests")}
            </Link>
          </Button>
        }
      />
    );
  }

  return (
    <div className="space-y-4">
      <Link
        href={routes.portal.home(organization, request.project.uuid)}
        className="text-muted-foreground hover:text-foreground inline-flex items-center gap-1.5 text-sm"
      >
        <ArrowLeft className="size-4" />
        {t("work.portal.requests")}
      </Link>
      <div className="space-y-1">
        <h1 className="text-xl font-semibold break-words">
          {request.subject || t("work.requests.no_subject")}
        </h1>
        <p className="text-muted-foreground text-sm">
          #{request.number} · {request.project.name}
          {request.category ? ` · ${request.category.name}` : ""}
          {` · ${request.contact_name}`}
          {` · ${datetime(request.created_at, undefined, locale)}`}
        </p>
        <ItemChip item={request.status} />
      </div>
      <Thread uuid={uuid} />
      <section className="bg-background space-y-3 rounded-lg border p-4">
        {request.status.category === "resolved" ? (
          <p className="text-muted-foreground text-sm">
            {t("work.portal.reopens")}
          </p>
        ) : null}
        <PortalComposer
          label={t("work.portal.reply")}
          submitLabel="work.portal.send"
          pending={reply.isPending}
          error={reply.error}
          onSend={reply.mutateAsync}
        />
      </section>
    </div>
  );
}
