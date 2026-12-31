"use client";

import { ExternalLink, GitPullRequest } from "lucide-react";
import Link from "next/link";
import { useState } from "react";

import { EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { routes } from "@/config/routes";
import {
  nightAgentReasonKey,
  useNightAgentRuns,
  useNightAgentSettings,
  useSaveNightAgentSettings,
} from "@/features/work/hooks/use-night-agent";
import { isWebUrl } from "@/features/work/lib/morning-summary";
import type {
  WorkNightAgentRun,
  WorkNightAgentSettings,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const PROVIDERS = ["anthropic", "openai"] as const;
type Provider = (typeof PROVIDERS)[number];

const LIMITS = [
  { key: "max_runs", min: 1, max: 20 },
  { key: "max_minutes", min: 5, max: 120 },
  { key: "max_cost_cents", min: 50, max: 5000 },
] as const;
type LimitKey = (typeof LIMITS)[number]["key"];

const STATUS_VARIANT = {
  running: "secondary",
  succeeded: "success",
  failed: "danger",
} as const;

/** The night agent of a project (CF-295): off by default, per project. */
export function ProjectNightAgentCard({
  project,
  archived,
}: {
  project: string;
  archived: boolean;
}) {
  const { t } = useLocale();
  const query = useNightAgentSettings(project);
  const runs = useNightAgentRuns(project, Boolean(query.data));
  if (!query.data) return null;
  const settings = query.data;
  return (
    <EntitySectionCard
      title={t("work.night_agent.title")}
      description={t("work.night_agent.description")}
    >
      <div className="space-y-4">
        <SettingsForm
          key={JSON.stringify(settings)}
          project={project}
          settings={settings}
          readOnly={!settings.can_manage || archived}
        />
        {settings.reasons.length ? (
          <div className="space-y-1">
            <p className="text-sm font-medium">
              {t("work.night_agent.blocked")}
            </p>
            <ul className="text-muted-foreground list-disc space-y-0.5 ps-4 text-sm">
              {settings.reasons.map((reason) => (
                <li key={reason}>{t(nightAgentReasonKey(reason))}</li>
              ))}
            </ul>
          </div>
        ) : null}
        {settings.can_manage ? null : (
          <p className="text-muted-foreground text-sm">
            {t("work.night_agent.managers_only")}
          </p>
        )}
        <div className="space-y-2">
          <p className="text-sm font-medium">{t("work.night_agent.runs")}</p>
          {runs.data?.length ? (
            <ul className="divide-y">
              {runs.data.map((run) => (
                <RunRow key={run.uuid} run={run} />
              ))}
            </ul>
          ) : (
            <p className="text-muted-foreground text-sm">
              {t("work.night_agent.no_runs")}
            </p>
          )}
        </div>
      </div>
    </EntitySectionCard>
  );
}

function SettingsForm({
  project,
  settings,
  readOnly,
}: {
  project: string;
  settings: WorkNightAgentSettings;
  readOnly: boolean;
}) {
  const { t } = useLocale();
  const save = useSaveNightAgentSettings(project);
  const [limits, setLimits] = useState<Record<LimitKey, string>>({
    max_runs: String(settings.max_runs),
    max_minutes: String(settings.max_minutes),
    max_cost_cents: String(settings.max_cost_cents),
  });
  const id = `work-night-agent-${project}`;
  const disabled = readOnly || save.isPending;
  const values = LIMITS.map((limit) => ({
    ...limit,
    value: Number(limits[limit.key]),
  }));
  const valid = values.every(
    (l) => Number.isInteger(l.value) && l.value >= l.min && l.value <= l.max,
  );
  const changed = values.some((l) => l.value !== settings[l.key]);
  return (
    <div className="space-y-3">
      <div className="flex items-center gap-3">
        <Switch
          id={id}
          checked={settings.enabled}
          disabled={
            disabled || (!settings.enabled && settings.reasons.length > 0)
          }
          onCheckedChange={(enabled) => save.mutate({ enabled })}
        />
        <Label htmlFor={id}>{t("work.night_agent.enabled")}</Label>
      </div>
      <div className="space-y-1">
        <Label htmlFor={`${id}-provider`}>
          {t("work.night_agent.provider")}
        </Label>
        <Select
          value={settings.provider}
          disabled={disabled}
          onValueChange={(provider) =>
            save.mutate({ provider: provider as Provider })
          }
        >
          <SelectTrigger id={`${id}-provider`} className="w-full sm:w-80">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {PROVIDERS.map((provider) => (
              <SelectItem key={provider} value={provider}>
                {t(`work.night_agent.providers.${provider}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <form
        className="grid gap-3 sm:grid-cols-[repeat(3,minmax(0,10rem))_auto] sm:items-end"
        onSubmit={(event) => {
          event.preventDefault();
          if (!valid || !changed) return;
          save.mutate(
            Object.fromEntries(values.map((l) => [l.key, l.value])) as Record<
              LimitKey,
              number
            >,
          );
        }}
      >
        {LIMITS.map((limit) => (
          <div key={limit.key} className="space-y-1">
            <Label htmlFor={`${id}-${limit.key}`}>
              {t(`work.night_agent.limits.${limit.key}`)}
            </Label>
            <Input
              id={`${id}-${limit.key}`}
              type="number"
              inputMode="numeric"
              min={limit.min}
              max={limit.max}
              value={limits[limit.key]}
              disabled={disabled}
              onChange={(event) =>
                setLimits((prev) => ({
                  ...prev,
                  [limit.key]: event.target.value,
                }))
              }
            />
          </div>
        ))}
        <Button
          type="submit"
          variant="outline"
          disabled={disabled || !valid || !changed}
        >
          {t("work.night_agent.save_limits")}
        </Button>
      </form>
      <p className="text-muted-foreground text-xs">
        {t("work.night_agent.limits_hint")}
      </p>
    </div>
  );
}

function RunRow({ run }: { run: WorkNightAgentRun }) {
  const { t, locale } = useLocale();
  return (
    <li className="space-y-1 py-2 first:pt-0 last:pb-0">
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-sm">
        <Link
          href={`${routes.cms.inbox}?c=${run.request.uuid}`}
          className="min-w-0 truncate font-medium hover:underline"
        >
          <span className="text-muted-foreground tabular-nums">
            #{run.request.number}
          </span>{" "}
          {run.request.subject || t("work.requests.no_subject")}
        </Link>
        <Badge variant={STATUS_VARIANT[run.status]} className="font-normal">
          {t(`work.night_agent.status.${run.status}`)}
        </Badge>
        <span className="text-muted-foreground text-xs">
          {new Date(run.created_at).toLocaleString(locale)}
        </span>
        {run.cost_cents ? (
          <span className="text-muted-foreground text-xs tabular-nums">
            {new Intl.NumberFormat(locale, {
              style: "currency",
              currency: "USD",
            }).format(run.cost_cents / 100)}
          </span>
        ) : null}
      </div>
      {run.status === "failed" ? (
        <p className="text-muted-foreground text-xs">
          {t(nightAgentReasonKey(run.reason))}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
        {isWebUrl(run.pull_request_url) ? (
          <a
            href={run.pull_request_url}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 underline-offset-4 hover:underline"
          >
            <GitPullRequest className="size-3.5" />
            {t("work.night_agent.pull_request")}
            <ExternalLink className="size-3" />
          </a>
        ) : null}
        {isWebUrl(run.preview_url) ? (
          <a
            href={run.preview_url}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 underline-offset-4 hover:underline"
          >
            {t("work.night_agent.preview")}
            <ExternalLink className="size-3" />
          </a>
        ) : null}
      </div>
      {run.summary ? (
        <p className="line-clamp-3 text-xs whitespace-pre-wrap">
          {run.summary}
        </p>
      ) : null}
      {run.tests ? (
        <p className="text-muted-foreground line-clamp-2 text-xs whitespace-pre-wrap">
          <span className="font-medium">{t("work.night_agent.tests")}:</span>{" "}
          {run.tests}
        </p>
      ) : null}
    </li>
  );
}
