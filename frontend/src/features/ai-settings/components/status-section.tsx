"use client";

import { useQuery } from "@tanstack/react-query";
import { ArrowRight } from "lucide-react";
import Link from "next/link";

import { EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { routes } from "@/config/routes";
import { relativeDatetime } from "@/lib/utils/format";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

import { activityKey } from "../hooks/use-agent-channels";
import { formatLatency, formatNumber } from "../lib/format";
import {
  aiSettingsService,
  type AIAgentActivity,
} from "../services/ai-settings.service";
import { QueryState, Stat } from "./parts";

const AI = routes.cms.settings.ai;

type State = AIAgentActivity["state"];

/** Colour of the state: green talks to customers, amber does not, red fails. */
const TONE: Record<State, string> = {
  live: "bg-emerald-500",
  outside_hours: "bg-emerald-500",
  draft: "bg-amber-500",
  summary: "bg-amber-500",
  no_channels: "bg-amber-500",
  off: "bg-muted-foreground",
  policy_off: "bg-muted-foreground",
  failing: "bg-destructive",
};

/** Where the state is changed. */
const STATE_LINK: Record<State, string> = {
  live: `${AI}?tab=agent`,
  outside_hours: `${AI}?tab=agent`,
  draft: `${AI}?tab=agent`,
  summary: `${AI}?tab=agent`,
  no_channels: "#ai-channels",
  off: `${AI}?tab=agent`,
  policy_off: `${AI}?tab=security`,
  failing: `${AI}?tab=runs`,
};

/** Where the cause of an unanswered message is fixed; absent: nothing to fix. */
const REASON_LINK: Record<string, string> = {
  no_source: routes.cms.settings.knowledge.root,
  not_sure: routes.cms.settings.knowledge.root,
  low_confidence: routes.cms.settings.knowledge.root,
  partial: routes.cms.settings.knowledge.root,
  credits: routes.cms.billing,
  policy_off: `${AI}?tab=security`,
  category: `${AI}?tab=agent`,
  outside_hours: `${AI}?tab=agent`,
  department_off: routes.cms.departments.root,
  channel_off: "#ai-channels",
  unavailable: `${AI}?tab=runs`,
  invalid_answer: `${AI}?tab=runs`,
};

/** Outcomes whose reason is worth a line of its own. */
const ANSWERED = ["answered", "courtesy", "question", "running", "draft_ready"];

const OUTCOME_VARIANT = {
  answered: "default",
  asked: "default",
  partial: "secondary",
  draft: "secondary",
  handoff: "outline",
  running: "outline",
  uninvolved: "outline",
  failed: "destructive",
} as const;

/**
 * The answer to "is the AI working?" (CF-263): one sentence about what
 * customers get right now, the last 24 hours in numbers, why messages were
 * not answered (with the place to fix it) and the newest messages.
 */
export function StatusSection({ slug }: { slug: string }) {
  const { t, locale } = useLocale();
  const query = useQuery({
    queryKey: activityKey(slug),
    queryFn: () => aiSettingsService.activity(slug),
    refetchInterval: 30_000,
  });
  const data = query.data;
  if (!data) {
    return (
      <QueryState
        loading={query.isLoading}
        error={query.isError}
        onRetry={() => void query.refetch()}
      />
    );
  }

  const count = (...outcomes: string[]) =>
    outcomes.reduce((sum, key) => sum + (data.outcomes[key] ?? 0), 0);
  const reasons = Object.entries(data.reasons)
    .filter(([code]) => !ANSWERED.includes(code))
    .sort((a, b) => b[1] - a[1])
    .slice(0, 6);
  const hint =
    data.state === "failing" && data.failing_since
      ? t("ai_settings.status.failing_hint", {
          since: relativeDatetime(data.failing_since, locale),
          reason: t(`ai_settings.reason.${data.failing_code || "other"}`),
        })
      : t(`ai_settings.status.${data.state}_hint`);

  return (
    <>
      <Card className="shadow-none" role="status">
        <CardContent className="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
          <div className="flex min-w-0 items-start gap-3">
            <span
              aria-hidden
              className={cn(
                "mt-1.5 size-3 shrink-0 rounded-full",
                TONE[data.state],
              )}
            />
            <div className="min-w-0 space-y-1">
              <h2 className="text-lg leading-snug font-semibold">
                {t(`ai_settings.status.${data.state}`)}
              </h2>
              <p className="text-muted-foreground text-sm">{hint}</p>
            </div>
          </div>
          <Button asChild variant="outline" className="shrink-0">
            <Link href={STATE_LINK[data.state]}>
              {t(`ai_settings.status.${data.state}_link`)}
            </Link>
          </Button>
        </CardContent>
      </Card>

      <EntitySectionCard
        title={t("ai_settings.status.day_title")}
        description={t("ai_settings.status.day_hint")}
      >
        <div className="space-y-5">
          <dl className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
            <Stat
              label={t("ai_settings.status.answered")}
              value={formatNumber(count("answered"), locale)}
            />
            <Stat
              label={t("ai_settings.status.asked")}
              value={formatNumber(count("asked"), locale)}
            />
            <Stat
              label={t("ai_settings.status.handoff")}
              value={formatNumber(count("handoff", "partial"), locale)}
            />
            <Stat
              label={t("ai_settings.status.drafts")}
              value={formatNumber(count("draft"), locale)}
            />
            <Stat
              label={t("ai_settings.status.failed")}
              value={formatNumber(count("failed"), locale)}
            />
            <Stat
              label={t("ai_settings.status.median")}
              value={
                data.median_seconds > 0
                  ? formatLatency(data.median_seconds * 1000, locale)
                  : "–"
              }
            />
          </dl>
          {reasons.length > 0 && (
            <div className="space-y-2">
              <h3 className="text-sm font-medium">
                {t("ai_settings.status.reasons_title")}
              </h3>
              <ul className="divide-y">
                {reasons.map(([code, total]) => (
                  <li
                    key={code}
                    className="flex items-center justify-between gap-3 py-2 text-sm"
                  >
                    <span className="min-w-0">
                      <span className="me-2 font-medium tabular-nums">
                        {formatNumber(total, locale)}
                      </span>
                      {t(`ai_settings.reason.${code}`)}
                    </span>
                    {REASON_LINK[code] && (
                      <Link
                        href={REASON_LINK[code]}
                        className="inline-flex shrink-0 items-center gap-1 font-medium underline underline-offset-4"
                      >
                        {t("ai_settings.status.fix")}
                        <ArrowRight className="size-3.5" />
                      </Link>
                    )}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
      </EntitySectionCard>

      <EntitySectionCard
        title={t("ai_settings.status.recent_title")}
        description={t("ai_settings.status.recent_hint")}
      >
        {data.items.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {t("ai_settings.status.recent_empty")}
          </p>
        ) : (
          <ul className="divide-y">
            {data.items.map((item) => (
              <li key={item.uuid}>
                <Link
                  href={`${routes.cms.inbox}?c=${item.conversation_uuid}`}
                  className="hover:bg-muted/50 flex flex-col gap-1 rounded-md px-2 py-2.5 sm:flex-row sm:items-center sm:gap-3"
                >
                  <Badge
                    variant={OUTCOME_VARIANT[item.outcome]}
                    className="shrink-0 font-normal"
                  >
                    {t(`ai_settings.outcome.${item.outcome}`)}
                  </Badge>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm">
                      {item.summary ||
                        t("ai_settings.status.conversation", {
                          number: item.conversation_number,
                        })}
                    </span>
                    {!ANSWERED.includes(item.reason_code) && (
                      <span className="text-muted-foreground block text-xs">
                        {t(`ai_settings.reason.${item.reason_code}`)}
                        {item.customer_notified &&
                          ` · ${t("ai_settings.status.notified")}`}
                      </span>
                    )}
                  </span>
                  <span className="text-muted-foreground shrink-0 text-xs">
                    {relativeDatetime(item.created_at, locale)}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        )}
      </EntitySectionCard>
    </>
  );
}
