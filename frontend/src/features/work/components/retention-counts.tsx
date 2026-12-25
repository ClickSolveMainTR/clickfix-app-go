"use client";

import type { WorkRetention } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const COUNTS = [
  "deleted_tasks",
  "task_files",
  "time_entries",
  "access_records",
  "channel_messages",
  "departed_members",
] as const;

/** How many records of each type a run destroys or destroyed (TMS-83). */
export function RetentionCounts({ counts }: { counts: WorkRetention["due"] }) {
  const { t, locale } = useLocale();
  return (
    <dl className="grid grid-cols-2 gap-4 sm:grid-cols-3">
      {COUNTS.map((name) => (
        <div key={name}>
          <dt className="text-muted-foreground text-xs">
            {t(`work.privacy.retention.counts.${name}`)}
          </dt>
          <dd className="text-lg font-semibold tabular-nums">
            {counts[name].toLocaleString(locale)}
          </dd>
        </div>
      ))}
    </dl>
  );
}
