"use client";

import Link from "next/link";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { Button } from "@/components/ui/button";
import { routes } from "@/config/routes";
import type { WorkConfigItem } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

/** A status, priority or label with its color. */
export function ItemChip({
  item,
}: {
  item: Pick<WorkConfigItem, "name" | "color">;
}) {
  return (
    <span className="inline-flex max-w-full min-w-0 items-center gap-1.5 text-sm">
      <span
        aria-hidden
        className="size-2.5 shrink-0 rounded-full"
        style={{ backgroundColor: item.color }}
      />
      <span className="truncate">{item.name}</span>
    </span>
  );
}

export function TaskLink({
  task,
}: {
  task: { uuid: string; code: string; title: string };
}) {
  return (
    <Link
      href={routes.cms.workTask(task.uuid)}
      className="min-w-0 truncate text-sm hover:underline"
    >
      <span className="text-muted-foreground tabular-nums">{task.code}</span>{" "}
      {task.title}
    </Link>
  );
}

/** Loading, error and empty states and "load more" around a list. */
export function PagedList({
  query,
  empty,
  children,
}: {
  query: {
    isLoading: boolean;
    isError: boolean;
    data?: unknown;
    refetch: () => unknown;
    hasNextPage: boolean;
    isFetchingNextPage: boolean;
    fetchNextPage: () => unknown;
  };
  /** Shown instead of the list; null when there is something to show. */
  empty: string | null;
  children: React.ReactNode;
}) {
  const { t } = useLocale();
  if (query.isLoading) return <Loading label={t("common.loading")} />;
  if (query.isError && !query.data) {
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t("work.tasks.load_part_failed")}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  if (empty) return <p className="text-muted-foreground text-sm">{empty}</p>;
  return (
    <div className="space-y-3">
      {children}
      {query.hasNextPage ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {t("work.tasks.actions.load_more")}
        </Button>
      ) : null}
    </div>
  );
}
