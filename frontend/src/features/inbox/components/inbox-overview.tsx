"use client";

import {
  AlarmClockOff,
  Inbox,
  type LucideIcon,
  UserCheck,
  UserX,
} from "lucide-react";
import Link from "next/link";
import type { ReactNode } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Skeleton } from "@/components/ui/skeleton";
import { routes } from "@/config/routes";
import { isApiError } from "@/lib/api";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

import { useInboxCounts, useInboxScope } from "../hooks/use-inbox";
import type { InboxView } from "../types";

type Tile = {
  key: "mine" | "unassigned" | "open" | "breached";
  labelKey: string;
  view: InboxView;
  icon: LucideIcon;
  /** Highlights the tile while its count is above zero. */
  alert?: boolean;
};

const TILES: Tile[] = [
  {
    key: "mine",
    labelKey: "cms.home.stats_mine",
    view: "mine",
    icon: UserCheck,
  },
  {
    key: "unassigned",
    labelKey: "cms.home.stats_unassigned",
    view: "unassigned",
    icon: UserX,
    alert: true,
  },
  { key: "open", labelKey: "cms.home.stats_open", view: "all", icon: Inbox },
  {
    key: "breached",
    labelKey: "cms.home.stats_breached",
    view: "breached",
    icon: AlarmClockOff,
    alert: true,
  },
];

function inboxHref(view: InboxView) {
  return view === "all" ? routes.cms.inbox : `${routes.cms.inbox}?view=${view}`;
}

/**
 * Dashboard summary of the inbox (CF-301): the caller's assigned,
 * unassigned, open and SLA-breached conversation counts, each linking to
 * its inbox view. With no conversation at all it shows `empty` instead;
 * without inbox access it shows nothing, and a failed load can be retried.
 */
export function InboxOverview({ empty }: { empty: ReactNode }) {
  const { t, locale } = useLocale();
  const { canRead } = useInboxScope();
  const counts = useInboxCounts();

  if (!canRead) return null;

  // 403: the module is off for this organization, not a failure.
  if (counts.isError && !counts.data) {
    if (isApiError(counts.error) && counts.error.status === 403) return null;
    return (
      <ErrorState
        className="py-8"
        title={t("cms.home.stats_error")}
        onRetry={() => void counts.refetch()}
      />
    );
  }

  if (counts.isLoading || !counts.data) {
    return (
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
        {TILES.map((tile) => (
          <Skeleton key={tile.key} className="h-24 rounded-2xl" />
        ))}
      </div>
    );
  }

  const data = counts.data;
  const total = Object.values(data.by_status ?? {}).reduce(
    (sum, n) => sum + n,
    0,
  );
  if (total === 0) return <>{empty}</>;

  return (
    <section
      className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4"
      data-widget="inbox-overview"
      aria-label={t("cms.home.stats_label")}
    >
      {TILES.map(({ key, labelKey, view, icon: Icon, alert }) => {
        const value = data[key];
        const highlight = alert && value > 0;
        return (
          <Link
            key={key}
            href={inboxHref(view)}
            className={cn(
              "bg-card hover:bg-accent/40 focus-visible:ring-ring flex flex-col gap-2 rounded-2xl border p-4 transition-colors focus-visible:ring-2 focus-visible:outline-none",
              highlight && "border-destructive/40",
            )}
          >
            <span className="text-muted-foreground flex items-center gap-2 text-sm font-medium">
              <Icon
                className={cn(
                  "size-4",
                  highlight ? "text-destructive" : "text-primary",
                )}
              />
              {t(labelKey)}
            </span>
            <span
              className={cn(
                "text-2xl font-semibold tracking-tight tabular-nums",
                highlight && "text-destructive",
              )}
            >
              {value.toLocaleString(locale)}
            </span>
          </Link>
        );
      })}
    </section>
  );
}
