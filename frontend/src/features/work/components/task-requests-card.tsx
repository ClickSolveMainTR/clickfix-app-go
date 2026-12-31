"use client";

import Link from "next/link";

import { EntitySectionCard } from "@/components/entity";
import { routes } from "@/config/routes";
import { CardLoadError, ItemChip } from "@/features/work/components/task-parts";
import { useTaskRequests } from "@/features/work/hooks/use-tasks";
import { useLocale } from "@/providers/locale-provider";

/** The customer requests behind a task (TMS-51); nothing without one. */
export function TaskRequestsCard({ task }: { task: string }) {
  const { t } = useLocale();
  const query = useTaskRequests(task);
  const { data } = query;
  if (query.isError && !data) {
    return (
      <CardLoadError
        title={t("work.request_tasks.requests_title")}
        query={query}
      />
    );
  }
  if (!data || !(data.items.length + data.hidden)) return null;
  return (
    <EntitySectionCard
      title={t("work.request_tasks.requests_title")}
      badge={data.items.length + data.hidden}
    >
      {data.items.length ? (
        <ul className="space-y-1">
          {data.items.map((request) => (
            <li
              key={request.uuid}
              className="flex min-w-0 items-center gap-2 text-sm"
            >
              <Link
                href={`${routes.cms.inbox}?c=${request.uuid}`}
                className="min-w-0 truncate hover:underline"
              >
                <span className="text-muted-foreground tabular-nums">
                  #{request.number}
                </span>{" "}
                {request.subject || t("work.requests.no_subject")}
              </Link>
              <span className="text-muted-foreground hidden shrink-0 text-xs sm:inline">
                {request.project.name}
              </span>
              <span className="ms-auto shrink-0">
                <ItemChip item={request.status} />
              </span>
            </li>
          ))}
        </ul>
      ) : null}
      {data.hidden ? (
        <p className="text-muted-foreground text-sm">
          {t("work.request_tasks.requests_hidden", { count: data.hidden })}
        </p>
      ) : null}
    </EntitySectionCard>
  );
}
