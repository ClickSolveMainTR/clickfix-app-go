"use client";

import { Square } from "lucide-react";
import { useEffect, useState } from "react";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useRunningTimer, useStopTimer } from "@/features/work/hooks/use-time";
import { formatDuration } from "@/features/work/lib/duration";
import { useLocale } from "@/providers/locale-provider";

/** The time since `start`, ticking every second. */
export function Elapsed({ start }: { start: string }) {
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, []);

  return (
    <span className="tabular-nums">
      {formatDuration((now - Date.parse(start)) / 1000, true)}
    </span>
  );
}

/**
 * The running timer of the caller with its stop button. Nothing is shown for
 * the timer of `shownTask`, whose panel already has it.
 */
export function RunningTimer({ shownTask }: { shownTask?: string }) {
  const { t } = useLocale();
  const timer = useRunningTimer().data?.timer;
  const stop = useStopTimer();

  if (!timer || (shownTask && timer.task?.uuid === shownTask)) return null;
  return (
    <Alert>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>
          {t("work.time.running")}
          {timer.task ? ` · ${timer.task.code} ${timer.task.title}` : ""}
          {" · "}
          <Elapsed key={timer.uuid} start={timer.started_at} />
        </span>
        <Button
          type="button"
          size="sm"
          disabled={stop.isPending}
          onClick={() => stop.mutate()}
        >
          <Square className="size-4" />
          {t("work.time.actions.stop")}
        </Button>
      </AlertDescription>
    </Alert>
  );
}
