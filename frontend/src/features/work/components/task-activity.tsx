"use client";

import { Timeline } from "@/components/common/timeline";
import { PagedList } from "@/features/work/components/task-parts";
import { useTaskActivity } from "@/features/work/hooks/use-tasks";
import { datetime, relativeDatetime } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

/** Who did what to the task, newest first. Values are not kept, only fields. */
export function TaskActivity({ task }: { task: string }) {
  const { t, locale } = useLocale();
  const { query, items } = useTaskActivity(task);
  return (
    <PagedList
      query={query}
      empty={items.length ? null : t("work.tasks.no_activity")}
    >
      <Timeline
        items={items.map((item) => ({
          id: item.uuid,
          title: t(`work.tasks.activity.${item.action}`, {
            name: item.actor
              ? `${item.actor.name} ${item.actor.surname}`.trim()
              : t("work.tasks.system"),
          }),
          description: item.changed_fields
            .map((field) => t(`work.tasks.fields.${field}`))
            .join(", "),
          meta: (
            <>
              <span title={datetime(item.created_at, undefined, locale)}>
                {relativeDatetime(item.created_at, locale)}
              </span>
              {item.automated ? ` · ${t("work.tasks.automated")}` : null}
            </>
          ),
        }))}
      />
    </PagedList>
  );
}
