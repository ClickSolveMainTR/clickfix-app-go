"use client";

import { Pencil, Play, Plus, Square, Trash2 } from "lucide-react";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Button } from "@/components/ui/button";
import { Elapsed } from "@/features/work/components/running-timer";
import { TimeEntryDialog } from "@/features/work/components/time-entry-dialog";
import {
  useDeleteTimeEntry,
  useRunningTimer,
  useStartTimer,
  useStopTimer,
  useTaskTime,
} from "@/features/work/hooks/use-time";
import { formatDuration } from "@/features/work/lib/duration";
import type { WorkTimeEntry } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Timer, entries and totals of one task (TMS-31). */
export function TaskTimePanel({ task }: { task: string }) {
  const { t, locale } = useLocale();
  const query = useTaskTime(task);
  const timer = useRunningTimer();
  const start = useStartTimer();
  const stop = useStopTimer();
  const remove = useDeleteTimeEntry();
  const [editing, setEditing] = useState<WorkTimeEntry | "new" | null>(null);
  const [deleting, setDeleting] = useState<WorkTimeEntry | null>(null);
  const when = new Intl.DateTimeFormat(locale, {
    dateStyle: "medium",
    timeStyle: "short",
  });

  if (query.isError) {
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t("work.time.load_failed")}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  const data = query.data;
  if (!data) return <Loading label={t("common.loading")} />;
  const running = timer.data?.timer;
  const here = running?.task?.uuid === task ? running : null;
  // The caller's running entry is the clock above, not a row of the list.
  const entries = data.entries.filter((entry) => entry.uuid !== here?.uuid);

  return (
    <div className="space-y-3">
      <div
        className={`flex flex-wrap items-center justify-between gap-3 rounded-md border p-4 ${
          here ? "border-primary/40 bg-primary/5" : ""
        }`}
      >
        <div>
          <p className="text-muted-foreground text-sm">
            {t(here ? "work.time.running" : "work.time.total_label")}
          </p>
          <p className="text-3xl font-semibold tabular-nums">
            {here ? (
              <Elapsed key={here.uuid} start={here.started_at} />
            ) : (
              formatDuration(data.total_seconds)
            )}
          </p>
          {here && data.total_seconds > 0 ? (
            <p className="text-muted-foreground text-sm">
              {t("work.time.total", {
                time: formatDuration(data.total_seconds),
              })}
            </p>
          ) : null}
        </div>
        <div className="flex flex-wrap gap-2">
          {here ? (
            <Button
              type="button"
              disabled={stop.isPending}
              onClick={() => stop.mutate()}
            >
              <Square className="size-4" />
              {t("work.time.actions.stop")}
            </Button>
          ) : data.can_log ? (
            <Button
              type="button"
              disabled={start.isPending || Boolean(running)}
              onClick={() => start.mutate(task)}
            >
              <Play className="size-4" />
              {t("work.time.actions.start")}
            </Button>
          ) : null}
          {data.can_log ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => setEditing("new")}
            >
              <Plus className="size-4" />
              {t("work.time.actions.add")}
            </Button>
          ) : null}
        </div>
      </div>
      {data.by_user.length > 1 ? (
        <p className="text-muted-foreground text-sm">
          {data.by_user
            .map(
              ({ user, seconds }) =>
                `${user.name} ${user.surname}: ${formatDuration(seconds)}`,
            )
            .join(" · ")}
        </p>
      ) : null}
      {entries.length === 0 ? (
        here ? null : (
          <p className="text-muted-foreground text-sm">
            {t("work.time.no_entries")}
          </p>
        )
      ) : (
        <ul className="divide-y rounded-md border">
          {entries.map((entry) => (
            <li
              key={entry.uuid}
              className="flex flex-wrap items-center gap-2 px-3 py-2 text-sm"
            >
              <div className="mr-auto">
                <p>
                  {entry.user.name} {entry.user.surname} ·{" "}
                  {when.format(new Date(entry.started_at))}
                </p>
                <p className="text-muted-foreground">
                  {t(entry.manual ? "work.time.manual" : "work.time.timer")}
                  {entry.note ? ` · ${entry.note}` : ""}
                </p>
              </div>
              <span className="tabular-nums">
                {entry.seconds === null
                  ? t("work.time.running")
                  : formatDuration(entry.seconds)}
              </span>
              {entry.can_edit && entry.ended_at ? (
                <>
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    aria-label={t("work.time.actions.edit")}
                    onClick={() => setEditing(entry)}
                  >
                    <Pencil className="size-4" />
                  </Button>
                  <Button
                    type="button"
                    size="icon"
                    variant="ghost"
                    aria-label={t("work.time.actions.delete")}
                    onClick={() => setDeleting(entry)}
                  >
                    <Trash2 className="size-4" />
                  </Button>
                </>
              ) : null}
            </li>
          ))}
        </ul>
      )}
      {editing ? (
        <TimeEntryDialog
          task={task}
          entry={editing === "new" ? undefined : editing}
          onClose={() => setEditing(null)}
        />
      ) : null}
      <ConfirmDialog
        open={Boolean(deleting)}
        title={t("work.time.delete_title")}
        description={t("work.time.delete_description")}
        confirmLabel={t("work.time.actions.delete")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setDeleting(null)}
        onConfirm={() => {
          if (deleting) {
            remove.mutate(deleting.uuid, {
              onSuccess: () => appToast.success(t("work.time.deleted")),
              onSettled: () => setDeleting(null),
            });
          }
        }}
      />
    </div>
  );
}
