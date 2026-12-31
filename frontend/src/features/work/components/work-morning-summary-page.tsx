"use client";

import { ExternalLink, GitPullRequest, Lock, Sunrise } from "lucide-react";
import Link from "next/link";
import { useMemo } from "react";

import { EmptyState } from "@/components/common/empty-state";
import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { EntityPage, EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { useMorningSummary } from "@/features/work/hooks/use-morning-summary";
import { nightAgentReasonKey } from "@/features/work/hooks/use-night-agent";
import { preAnalysisReasonKey } from "@/features/work/hooks/use-pre-analysis";
import {
  formatDay,
  formatInZone,
  groupByProject,
  isWebUrl,
} from "@/features/work/lib/morning-summary";
import type {
  WorkMorningSummary,
  WorkMorningSummaryAnalysis,
  WorkMorningSummaryNightAgent,
  WorkMorningSummaryRequest,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

/** States a pull request link has a label for. */
const PR_STATES = new Set(["open", "draft", "merged", "closed", "deleted"]);

/**
 * `/work/morning-summary`: what came in at night (CF-296), as the caller may
 * see it now. Every customer field is plain text.
 */
export function WorkMorningSummaryPage() {
  const { t } = useLocale();
  const query = useMorningSummary();
  const title = t("work.morning_summary.page_title");

  return (
    <EntityPage
      title={title}
      description={t("work.morning_summary.page_description")}
      permission={permissions.tenant.work.access}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        { label: title },
      ]}
    >
      {query.isError ? (
        <ErrorState
          title={t("work.morning_summary.load_failed")}
          onRetry={() => void query.refetch()}
        />
      ) : !query.data ? (
        <Loading label={t("common.loading")} />
      ) : !query.data.enabled ? (
        <DisabledState />
      ) : !query.data.summary ? (
        <EmptyState
          icon={<Sunrise className="text-signal size-5" />}
          title={t("work.morning_summary.none_title")}
          description={t("work.morning_summary.none_description")}
        />
      ) : (
        <Summary summary={query.data.summary} />
      )}
    </EntityPage>
  );
}

function DisabledState() {
  const { t } = useLocale();
  const { can } = usePermission();
  const mayManage = can(permissions.tenant.work.admin);
  return (
    <EmptyState
      icon={<Sunrise className="text-signal size-5" />}
      title={t("work.morning_summary.disabled_title")}
      description={t(
        mayManage
          ? "work.morning_summary.disabled_description_admin"
          : "work.morning_summary.disabled_description",
      )}
      action={
        mayManage ? (
          <Button asChild size="sm" variant="outline">
            <Link href={routes.cms.workSettings}>
              {t("work.morning_summary.open_settings")}
            </Link>
          </Button>
        ) : undefined
      }
    />
  );
}

function Summary({ summary }: { summary: WorkMorningSummary }) {
  const { t, locale } = useLocale();
  const projects = useMemo(
    () => groupByProject(summary.requests),
    [summary.requests],
  );
  const { counts, timezone } = summary;

  return (
    <div className="space-y-4">
      <div className="space-y-1">
        <h2 className="text-lg font-semibold tracking-tight">
          {formatDay(summary.day, locale)}
        </h2>
        <p className="text-muted-foreground text-sm">
          {t("work.morning_summary.window", {
            from: formatInZone(summary.window_start, timezone, locale),
            to: formatInZone(summary.window_end, timezone, locale),
            timezone,
          })}
        </p>
      </div>

      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5">
        <StatTile
          label={t("work.morning_summary.counts.requests")}
          value={counts.requests}
        />
        <StatTile
          label={t("work.morning_summary.counts.ready")}
          value={counts.ready}
        />
        <StatTile
          label={t("work.morning_summary.counts.attention")}
          hint={t("work.morning_summary.counts.attention_hint")}
          value={counts.attention}
        />
        <StatTile
          label={t("work.morning_summary.counts.pull_requests")}
          value={counts.pull_requests}
        />
        <StatTile
          label={t("work.morning_summary.counts.approvals")}
          value={counts.approvals}
          href={counts.approvals ? routes.cms.workApprovals : undefined}
          linkLabel={t("work.morning_summary.counts.approvals_link")}
        />
      </div>

      {projects.length ? (
        projects.map((project) => (
          <EntitySectionCard
            key={project.uuid}
            title={project.name}
            badge={project.requests.length}
            actions={
              project.private ? (
                <Badge variant="outline" className="gap-1 font-normal">
                  <Lock className="size-3" aria-hidden />
                  {t("work.morning_summary.private_project")}
                </Badge>
              ) : undefined
            }
          >
            <ul className="divide-y">
              {project.requests.map((request) => (
                <RequestRow
                  key={request.uuid}
                  request={request}
                  timezone={timezone}
                />
              ))}
            </ul>
          </EntitySectionCard>
        ))
      ) : (
        <p className="text-muted-foreground text-sm">
          {t("work.morning_summary.no_requests")}
        </p>
      )}
    </div>
  );
}

function StatTile({
  label,
  value,
  hint,
  href,
  linkLabel,
}: {
  label: string;
  value: number;
  hint?: string;
  href?: string;
  linkLabel?: string;
}) {
  return (
    <div className="bg-card rounded-lg border p-3">
      <p className="text-muted-foreground text-xs font-medium">{label}</p>
      <p className="mt-1 text-2xl font-semibold tabular-nums">{value}</p>
      {hint ? (
        <p className="text-muted-foreground mt-0.5 text-xs">{hint}</p>
      ) : null}
      {href && linkLabel ? (
        <Link
          href={href}
          className="text-primary mt-1 inline-block text-xs font-medium underline-offset-4 hover:underline"
        >
          {linkLabel}
        </Link>
      ) : null}
    </div>
  );
}

function RequestRow({
  request,
  timezone,
}: {
  request: WorkMorningSummaryRequest;
  timezone: string;
}) {
  const { t, locale } = useLocale();
  return (
    <li className="space-y-1.5 py-3 first:pt-0 last:pb-0">
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
        <Link
          href={`${routes.cms.inbox}?c=${request.uuid}`}
          className="min-w-0 truncate text-sm font-medium hover:underline"
        >
          <span className="text-muted-foreground tabular-nums">
            #{request.number}
          </span>{" "}
          {request.subject || t("work.requests.no_subject")}
        </Link>
        <span className="text-muted-foreground text-xs">
          {formatInZone(request.created_at, timezone, locale)}
        </span>
        {request.analysis ? (
          <AnalysisBadges analysis={request.analysis} />
        ) : null}
      </div>
      {request.analysis?.status === "failed" ? (
        <p className="text-muted-foreground text-xs">
          {t(preAnalysisReasonKey(request.analysis.reason ?? null))}
        </p>
      ) : null}
      {request.night_agent ? (
        <NightAgentLine night={request.night_agent} />
      ) : null}
      {request.pull_requests.length ? (
        <ul className="space-y-1">
          {request.pull_requests.map((pr) => (
            <li
              key={pr.url}
              className="flex min-w-0 items-center gap-2 text-sm"
            >
              <GitPullRequest className="text-muted-foreground size-3.5 shrink-0" />
              {isWebUrl(pr.url) ? (
                <a
                  href={pr.url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex min-w-0 items-center gap-1 underline-offset-4 hover:underline"
                >
                  <span className="truncate">{pr.title || pr.url}</span>
                  <ExternalLink className="size-3 shrink-0" />
                </a>
              ) : (
                <span className="truncate">{pr.title}</span>
              )}
              {pr.state ? (
                <Badge variant="secondary" className="shrink-0 font-normal">
                  {PR_STATES.has(pr.state)
                    ? t(`work.git_links.states.${pr.state}`)
                    : pr.state}
                </Badge>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  );
}

function AnalysisBadges({
  analysis,
}: {
  analysis: WorkMorningSummaryAnalysis;
}) {
  const { t } = useLocale();
  const variant = {
    ready: "success",
    pending: "secondary",
    failed: "danger",
    rejected: "outline",
  } as const;
  return (
    <>
      <Badge variant={variant[analysis.status]} className="font-normal">
        {t(`work.morning_summary.analysis.${analysis.status}`)}
      </Badge>
      {analysis.questions ? (
        <Badge variant="warning" className="font-normal">
          {t("work.morning_summary.analysis.questions", {
            count: analysis.questions,
          })}
        </Badge>
      ) : null}
      {analysis.acceptance ? (
        <Badge variant="outline" className="font-normal">
          {t("work.morning_summary.analysis.acceptance", {
            count: analysis.acceptance,
          })}
        </Badge>
      ) : null}
    </>
  );
}

/** What the night agent did with the request (CF-295). */
function NightAgentLine({ night }: { night: WorkMorningSummaryNightAgent }) {
  const { t } = useLocale();
  return (
    <p className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-xs">
      <span className="text-muted-foreground">
        {t("work.night_agent.title")}:
      </span>
      <Badge
        variant={night.status === "failed" ? "danger" : "secondary"}
        className="font-normal"
      >
        {t(`work.night_agent.status.${night.status}`)}
      </Badge>
      {night.status === "failed" ? (
        <span className="text-muted-foreground">
          {t(nightAgentReasonKey(night.reason))}
        </span>
      ) : null}
      {night.pull_request_url && isWebUrl(night.pull_request_url) ? (
        <a
          href={night.pull_request_url}
          target="_blank"
          rel="noopener noreferrer"
          className="inline-flex items-center gap-1 underline-offset-4 hover:underline"
        >
          {t("work.night_agent.draft_pull_request")}
          <ExternalLink className="size-3" />
        </a>
      ) : null}
    </p>
  );
}
