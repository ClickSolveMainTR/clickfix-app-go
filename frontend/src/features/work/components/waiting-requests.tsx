"use client";

import { Check, ShieldAlert, UserX, X } from "lucide-react";
import Link from "next/link";
import { useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import {
  useApproveRequest,
  useRejectRequest,
  useWaitingRequests,
} from "@/features/work/hooks/use-requests";
import type { WorkWaitingRequest } from "@/features/work/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const STEP = 5;
/** The most the API gives at once. */
const MAX = 100;

type Reason = WorkWaitingRequest["reason"];

/** Why a mail waits; forged senders stand out. */
export function WaitingReason({ reason }: { reason: Reason }) {
  const { t } = useLocale();
  const Icon = reason === "unverified" ? ShieldAlert : UserX;
  return (
    <Badge
      variant={reason === "unverified" ? "warning" : "secondary"}
      className="gap-1"
    >
      <Icon className="size-3" />
      {t(`work.requests.waiting.reasons.${reason}`)}
    </Badge>
  );
}

/** Approve or turn down a conversation that waits in a project (TMS-50). */
export function WaitingActions({
  conversation,
  project,
  reason,
}: {
  conversation: string;
  project: string;
  reason: Reason;
}) {
  const { t } = useLocale();
  const approve = useApproveRequest(conversation);
  const reject = useRejectRequest(conversation);
  const [action, setAction] = useState<"approve" | "reject">("reject");
  const [asking, setAsking] = useState(false);
  const pending = approve.isPending || reject.isPending;
  const ask = (next: typeof action) => {
    setAction(next);
    setAsking(true);
  };
  const close = () => setAsking(false);
  return (
    <div className="flex shrink-0 gap-2">
      <Button
        type="button"
        size="sm"
        disabled={pending}
        onClick={() =>
          // Anybody may have written the address: think twice.
          reason === "unverified" ? ask("approve") : approve.mutate(project)
        }
      >
        <Check className="size-4" />
        {t("work.requests.waiting.approve")}
      </Button>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={pending}
        onClick={() => ask("reject")}
      >
        <X className="size-4" />
        {t("work.requests.waiting.reject")}
      </Button>
      <ConfirmDialog
        open={asking}
        title={t(`work.requests.waiting.${action}_title`)}
        description={t(`work.requests.waiting.${action}_description`)}
        confirmLabel={t(`work.requests.waiting.${action}`)}
        isPending={pending}
        onCancel={close}
        onConfirm={() =>
          action === "approve"
            ? approve.mutate(project, { onSettled: close })
            : reject.mutate(undefined, { onSettled: close })
        }
      />
    </div>
  );
}

/** The waiting box of a project: mail from people it did not invite (TMS-50). */
export function ProjectWaitingRequests({
  project,
  canEdit,
}: {
  project: string;
  canEdit: boolean;
}) {
  const { t, locale } = useLocale();
  const { can } = usePermission();
  const [limit, setLimit] = useState(STEP);
  const { data, isError, isFetching } = useWaitingRequests(project, limit);
  const mayDecide = canEdit && can(permissions.tenant.conversations.manage);
  if (isError) {
    return (
      <p role="alert" className="text-destructive mb-4 text-sm">
        {t("work.requests.waiting.load_failed")}
      </p>
    );
  }
  if (!data?.total) return null;
  return (
    <section
      aria-label={t("work.requests.waiting.title")}
      className="mb-4 rounded-lg border p-3"
    >
      <h3 className="flex items-center gap-2 text-sm font-semibold">
        {t("work.requests.waiting.title")}
        <Badge variant="secondary">{data.total}</Badge>
      </h3>
      <p className="text-muted-foreground mt-0.5 text-xs">
        {t("work.requests.waiting.description")}
      </p>
      <ul className="mt-2 divide-y">
        {data.items.map((item) => (
          <li
            key={item.uuid}
            className="flex flex-wrap items-center gap-x-4 gap-y-2 py-2.5"
          >
            <div className="min-w-0 flex-1 basis-64">
              <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                <Link
                  href={`${routes.cms.inbox}?c=${item.uuid}`}
                  className="min-w-0 truncate text-sm font-medium hover:underline"
                >
                  {item.subject || t("work.requests.no_subject")}
                </Link>
                <WaitingReason reason={item.reason} />
              </div>
              <p className="text-muted-foreground text-xs break-words">
                {[
                  item.contact.name,
                  item.email === item.contact.name ? "" : item.email,
                  datetime(item.created_at, undefined, locale),
                ]
                  .filter(Boolean)
                  .join(" · ")}
              </p>
              <p className="text-muted-foreground truncate text-xs">
                {item.preview}
              </p>
            </div>
            {mayDecide ? (
              <WaitingActions
                conversation={item.uuid}
                project={project}
                reason={item.reason}
              />
            ) : null}
          </li>
        ))}
      </ul>
      {data.total > data.items.length && limit < MAX ? (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={isFetching}
          onClick={() => setLimit(limit === STEP ? 25 : MAX)}
        >
          {t("work.requests.waiting.more")}
        </Button>
      ) : null}
    </section>
  );
}
