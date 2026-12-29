"use client";

import Link from "next/link";

import { MarkdownContent } from "@/components/markdown/markdown-content";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { routes } from "@/config/routes";
import {
  useOwnPrivacyNotice,
  useReadPrivacyNotice,
} from "@/features/work/hooks/use-privacy";
import { useLocale } from "@/providers/locale-provider";

/**
 * The privacy notice of the organization, until the user confirms that they
 * read it (TMS-82). It cannot be closed, only left. When it cannot be loaded
 * the page stays usable.
 */
export function PrivacyNoticeGate() {
  const { t } = useLocale();
  const own = useOwnPrivacyNotice().data;
  const read = useReadPrivacyNotice();
  if (!own?.must_read || !own.notice) return null;
  const { uuid, title, body } = own.notice;

  return (
    <Dialog open>
      <DialogContent hideClose className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{t("work.privacy.gate_hint")}</DialogDescription>
        </DialogHeader>
        <MarkdownContent markdown={body} className="min-w-0 text-sm" />
        <DialogFooter>
          <Button asChild variant="outline">
            <Link href={routes.cms.home}>{t("work.privacy.leave")}</Link>
          </Button>
          <Button
            type="button"
            disabled={read.isPending}
            onClick={() => read.mutate(uuid)}
          >
            {t("work.privacy.confirm_read")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
