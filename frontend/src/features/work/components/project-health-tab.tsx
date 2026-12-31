"use client";

import { Copy } from "lucide-react";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { OutageRequestsCard } from "@/features/work/components/outage-requests-card";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  useCreateUptimeWebhook,
  useDeleteUptimeWebhook,
  useMonitorEvents,
  useProjectMonitors,
  useUptimeWebhook,
} from "@/features/work/hooks/use-projects";
import type {
  WorkEnvironmentMonitor,
  WorkProjectDetail,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

function State({ up }: { up: boolean | null }) {
  const { t } = useLocale();
  if (up === null)
    return <Badge variant="outline">{t("work.projects.health.unknown")}</Badge>;
  return (
    <Badge variant={up ? "success" : "danger"}>
      {t(`work.projects.monitors.${up ? "up" : "down"}`)}
    </Badge>
  );
}

function Copyable({ label, value }: { label: string; value: string }) {
  const { t } = useLocale();
  return (
    <div className="space-y-1">
      <p className="text-sm font-medium">{label}</p>
      <div className="flex gap-2">
        <Input readOnly value={value} aria-label={label} />
        <Button
          type="button"
          variant="outline"
          size="icon"
          aria-label={`${t("work.projects.repositories.copy")}: ${label}`}
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(value);
              appToast.success(t("work.projects.repositories.copied"));
            } catch {
              appToast.error(t("common.error_generic"));
            }
          }}
        >
          <Copy className="size-4" />
        </Button>
      </div>
    </div>
  );
}

function WebhookCard({
  project,
  readOnly,
}: {
  project: string;
  readOnly: boolean;
}) {
  const { t, locale } = useLocale();
  const query = useUptimeWebhook(project);
  const create = useCreateUptimeWebhook(project);
  const remove = useDeleteUptimeWebhook(project);
  const [confirm, setConfirm] = useState<"replace" | "remove" | null>(null);
  const hook = query.data;
  const created = create.data;
  const make = () => create.mutate(undefined);

  return (
    <EntitySectionCard
      title={t("work.projects.health.webhook.title")}
      description={t("work.projects.health.webhook.description")}
      actions={
        readOnly || query.data === undefined ? null : hook ? (
          <div className="flex gap-2">
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setConfirm("replace")}
            >
              {t("work.projects.health.webhook.replace")}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="text-destructive"
              onClick={() => setConfirm("remove")}
            >
              {t("work.projects.health.webhook.remove")}
            </Button>
          </div>
        ) : (
          <Button
            type="button"
            size="sm"
            disabled={create.isPending}
            onClick={make}
          >
            {t("work.projects.health.webhook.create")}
          </Button>
        )
      }
    >
      {create.isError ? (
        <p role="alert" className="text-destructive text-sm">
          {t("common.error_generic")}
        </p>
      ) : query.data === undefined ? (
        query.isError ? (
          <ErrorState
            className="py-6"
            title={t("common.error_generic")}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <Loading label={t("common.loading")} />
        )
      ) : hook ? (
        <p className="text-muted-foreground text-sm">
          {hook.last_delivery_at
            ? t("work.projects.repositories.last_delivery", {
                date: new Date(hook.last_delivery_at).toLocaleString(locale),
              })
            : t("work.projects.repositories.never")}
        </p>
      ) : (
        <p className="text-muted-foreground text-sm">
          {t("work.projects.health.webhook.none")}
        </p>
      )}
      {created && hook?.uuid === created.uuid ? (
        <div className="mt-4 space-y-3 rounded-md border p-3">
          <p className="text-sm">{t("work.projects.health.webhook.once")}</p>
          <Copyable
            label={t("work.projects.health.webhook.url")}
            value={`${window.location.origin}/api/v1/webhooks/work/uptime/${created.uuid}`}
          />
          <Copyable
            label={t("work.projects.health.webhook.header")}
            value={JSON.stringify({ "X-Webhook-Secret": created.secret })}
          />
        </div>
      ) : null}
      <ConfirmDialog
        open={confirm !== null}
        title={t(`work.projects.health.webhook.${confirm ?? "remove"}_title`)}
        description={t("work.projects.health.webhook.confirm_description")}
        confirmLabel={t(`work.projects.health.webhook.${confirm ?? "remove"}`)}
        variant="destructive"
        isPending={create.isPending || remove.isPending}
        onCancel={() => setConfirm(null)}
        onConfirm={() => {
          const done = { onSettled: () => setConfirm(null) };
          if (confirm === "replace") create.mutate(undefined, done);
          else remove.mutate(undefined, done);
        }}
      />
    </EntitySectionCard>
  );
}

/** "Sağlık" tab: what the monitors of the environments report (TMS-58). */
export function ProjectHealthTab({
  project,
  canEdit,
  readOnly,
}: {
  project: WorkProjectDetail;
  canEdit: boolean;
  readOnly: boolean;
}) {
  const { t, locale } = useLocale();
  const monitors = useProjectMonitors(project.uuid);
  const events = useMonitorEvents(project.uuid);
  const all = monitors.data ?? [];
  const down = all.filter((m) => m.up === false).length;
  const environment = (uuid: string) =>
    project.environments.find((e) => e.uuid === uuid)?.name ?? "";
  const row = (monitor: WorkEnvironmentMonitor) => (
    <li key={monitor.uuid} className="flex items-center gap-3 py-3">
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium">{monitor.name}</p>
        <p className="text-muted-foreground text-xs">
          {environment(monitor.environment_uuid)} ·{" "}
          {t(`work.projects.monitors.providers.${monitor.provider}`)}
          {monitor.checked_at
            ? ` · ${new Date(monitor.checked_at).toLocaleString(locale)}`
            : ""}
        </p>
      </div>
      <State up={monitor.up} />
    </li>
  );

  return (
    <>
      <EntitySectionCard
        title={t("work.projects.health.title")}
        description={
          down
            ? t("work.projects.health.outage", { count: down })
            : all.some((m) => m.up)
              ? t("work.projects.health.fine")
              : t("work.projects.health.description")
        }
        badge={all.length}
      >
        {!monitors.data ? (
          monitors.isError ? (
            <ErrorState
              className="py-6"
              title={t("common.error_generic")}
              onRetry={() => void monitors.refetch()}
            />
          ) : (
            <Loading label={t("common.loading")} />
          )
        ) : all.length ? (
          <ul className="divide-y">{all.map(row)}</ul>
        ) : (
          <p className="text-muted-foreground py-6 text-center text-sm">
            {t("work.projects.health.empty")}
          </p>
        )}
      </EntitySectionCard>
      <EntitySectionCard
        title={t("work.projects.health.history")}
        description={t("work.projects.health.history_description")}
      >
        {!events.data ? (
          events.isError ? (
            <ErrorState
              className="py-6"
              title={t("common.error_generic")}
              onRetry={() => void events.refetch()}
            />
          ) : (
            <Loading label={t("common.loading")} />
          )
        ) : events.data.length ? (
          <ul className="divide-y">
            {events.data.map((event) => (
              <li key={event.uuid} className="flex items-center gap-3 py-3">
                <State up={event.up} />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">
                    {event.name} · {environment(event.environment_uuid)}
                  </p>
                  <p className="text-muted-foreground truncate text-xs">
                    {new Date(event.occurred_at).toLocaleString(locale)}
                    {event.message ? ` · ${event.message}` : ""}
                  </p>
                </div>
              </li>
            ))}
          </ul>
        ) : (
          <p className="text-muted-foreground py-6 text-center text-sm">
            {t("work.projects.health.no_history")}
          </p>
        )}
      </EntitySectionCard>
      {canEdit && !readOnly ? (
        <OutageRequestsCard project={project.uuid} />
      ) : null}
      {canEdit ? (
        <WebhookCard project={project.uuid} readOnly={readOnly} />
      ) : null}
    </>
  );
}
