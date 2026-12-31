"use client";

import { ShieldAlert } from "lucide-react";
import { useEffect, useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  useEndBreakGlass,
  useOpenBreakGlass,
} from "@/features/work/hooks/use-access";
import type { WorkBreakGlass } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

/** Asks before break-glass access ends; open while `uuid` is set. */
export function EndBreakGlassDialog({
  uuid,
  onClose,
}: {
  uuid: string;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const end = useEndBreakGlass();
  return (
    <ConfirmDialog
      open={Boolean(uuid)}
      title={t("work.access.break_glass.close_title")}
      description={t("work.access.break_glass.close_description")}
      confirmLabel={t("work.access.break_glass.close")}
      isPending={end.isPending}
      onCancel={onClose}
      onConfirm={() => end.mutate(uuid, { onSettled: onClose })}
    />
  );
}

/** Shows for as long as the caller's own break-glass access is open. */
export function BreakGlassBanner() {
  const open = useOpenBreakGlass();
  // The key starts the clock anew when access opens.
  return open ? <Countdown key={open.uuid} access={open} /> : null;
}

function Countdown({ access }: { access: WorkBreakGlass }) {
  const { t } = useLocale();
  const [closing, setClosing] = useState("");
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 15_000);
    return () => window.clearInterval(timer);
  }, []);

  const minutes = Math.ceil(
    (new Date(access.expires_at).getTime() - now) / 60_000,
  );
  if (minutes <= 0) return null;
  return (
    <Alert variant="destructive" className="mb-4">
      <ShieldAlert />
      <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
        {t("work.access.break_glass.banner", { count: minutes })}
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => setClosing(access.uuid)}
        >
          {t("work.access.break_glass.close")}
        </Button>
      </AlertDescription>
      <EndBreakGlassDialog uuid={closing} onClose={() => setClosing("")} />
    </Alert>
  );
}
