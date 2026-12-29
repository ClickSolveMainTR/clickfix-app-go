"use client";

import { Copy, Mail } from "lucide-react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useProjectMailboxes } from "@/features/work/hooks/use-mailboxes";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** The addresses whose mail becomes requests of the project (TMS-48). */
export function ProjectMailboxes({ project }: { project: string }) {
  const { t } = useLocale();
  const { data, isError } = useProjectMailboxes(project);
  if (isError) {
    return (
      <p role="alert" className="text-destructive mb-4 text-sm">
        {t("work.mailboxes.load_failed")}
      </p>
    );
  }
  if (!data?.length) return null;
  return (
    <section
      aria-label={t("work.mailboxes.title")}
      className="mb-4 rounded-lg border p-3"
    >
      <p className="text-muted-foreground text-xs">
        {t("work.mailboxes.description")}
      </p>
      <ul className="mt-1 flex flex-wrap gap-x-4 gap-y-1">
        {data.map((mailbox) => (
          <li
            key={mailbox.uuid}
            className="flex min-w-0 items-center gap-1.5 text-sm"
          >
            <Mail className="text-muted-foreground size-4 shrink-0" />
            <span className="font-medium break-all">{mailbox.address}</span>
            {mailbox.status === "active" ? null : (
              <Badge variant="warning">
                {t(
                  mailbox.status === "paused"
                    ? "work.mailboxes.paused"
                    : "work.mailboxes.broken",
                )}
              </Badge>
            )}
            <Button
              type="button"
              variant="ghost"
              size="icon-sm"
              aria-label={t("work.mailboxes.copy", {
                address: mailbox.address,
              })}
              onClick={() =>
                void navigator.clipboard
                  .writeText(mailbox.address)
                  .then(() => appToast.success(t("work.mailboxes.copied")))
              }
            >
              <Copy className="size-4" />
            </Button>
          </li>
        ))}
      </ul>
    </section>
  );
}
