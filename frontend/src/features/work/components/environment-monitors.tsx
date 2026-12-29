"use client";

import { Plus, X } from "lucide-react";
import { useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Permission } from "@/config/permissions";
import { useTenant } from "@/features/tenant/components/tenant-provider";
import {
  useLinkMonitor,
  useMonitorOptions,
  useUnlinkMonitor,
} from "@/features/work/hooks/use-projects";
import type { WorkEnvironmentMonitor } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";

type Provider = WorkEnvironmentMonitor["provider"];

function LinkMonitorForm({
  project,
  environment,
  onClose,
}: {
  project: string;
  environment: string;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const { permissions } = useTenant();
  // The same pair the uptime monitor screen needs.
  const canPick =
    permissions.includes(Permission.TenantSchedulesRead) &&
    permissions.includes(Permission.TenantConversationsReadAll);
  const [provider, setProvider] = useState<Provider>(
    canPick ? "clickfix" : "uptime_kuma",
  );
  const [monitor, setMonitor] = useState("");
  const [name, setName] = useState("");
  const options = useMonitorOptions(project, canPick);
  const link = useLinkMonitor(project);
  const code = isApiError(link.error) ? link.error.status : 0;
  const select =
    "border-input bg-background h-9 w-full rounded-md border px-3 text-sm";
  const ready = provider === "clickfix" ? monitor : name.trim();

  return (
    <form
      className="space-y-4"
      onSubmit={(event) => {
        event.preventDefault();
        link.mutate(
          {
            environment,
            body:
              provider === "clickfix"
                ? { provider, monitor_uuid: monitor }
                : { provider, name: name.trim() },
          },
          { onSuccess: onClose },
        );
      }}
    >
      {canPick ? (
        <div className="space-y-1">
          <Label htmlFor="monitor-provider">
            {t("work.projects.monitors.source")}
          </Label>
          <select
            id="monitor-provider"
            className={select}
            value={provider}
            onChange={(event) => setProvider(event.target.value as Provider)}
          >
            <option value="clickfix">
              {t("work.projects.monitors.providers.clickfix")}
            </option>
            <option value="uptime_kuma">
              {t("work.projects.monitors.providers.uptime_kuma")}
            </option>
          </select>
        </div>
      ) : null}
      {provider === "clickfix" ? (
        <div className="space-y-1">
          <Label htmlFor="monitor">{t("work.projects.monitors.monitor")}</Label>
          <select
            id="monitor"
            className={select}
            value={monitor}
            onChange={(event) => setMonitor(event.target.value)}
          >
            <option value="">{t("work.projects.monitors.choose")}</option>
            {(options.data ?? []).map((item) => (
              <option key={item.uuid} value={item.uuid}>
                {item.name} ({item.url})
              </option>
            ))}
          </select>
          {options.data && !options.data.length ? (
            <p className="text-muted-foreground text-xs">
              {t("work.projects.monitors.no_options")}
            </p>
          ) : null}
        </div>
      ) : (
        <div className="space-y-1">
          <Label htmlFor="monitor-name">
            {t("work.projects.monitors.kuma_name")}
          </Label>
          <Input
            id="monitor-name"
            value={name}
            maxLength={200}
            onChange={(event) => setName(event.target.value)}
          />
          <p className="text-muted-foreground text-xs">
            {t("work.projects.monitors.kuma_hint")}
          </p>
        </div>
      )}
      {link.isError || options.isError ? (
        <p role="alert" className="text-destructive text-sm">
          {code === 409
            ? t("work.projects.monitors.taken")
            : t("common.error_generic")}
        </p>
      ) : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t("form.cancel")}
        </Button>
        <Button type="submit" disabled={!ready || link.isPending}>
          {t("work.projects.monitors.add")}
        </Button>
      </DialogFooter>
    </form>
  );
}

/** Monitors under one environment of the "Ortamlar" tab (TMS-57). */
export function EnvironmentMonitors({
  project,
  environment,
  name,
  monitors,
  canManage,
}: {
  project: string;
  environment: string;
  name: string;
  monitors: WorkEnvironmentMonitor[];
  canManage: boolean;
}) {
  const { t } = useLocale();
  const unlink = useUnlinkMonitor(project);
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<WorkEnvironmentMonitor | null>(null);

  return (
    <div className="flex w-full flex-wrap items-center gap-2">
      {monitors.map((monitor) => (
        <Badge key={monitor.uuid} variant="outline" className="gap-1.5 py-1">
          {monitor.up === null ? null : (
            <span
              className={
                monitor.up
                  ? "size-2 rounded-full bg-emerald-500"
                  : "bg-destructive size-2 rounded-full"
              }
              role="img"
              aria-label={t(
                `work.projects.monitors.${monitor.up ? "up" : "down"}`,
              )}
            />
          )}
          {monitor.name}
          <span className="text-muted-foreground">
            {t(`work.projects.monitors.providers.${monitor.provider}`)}
          </span>
          {canManage ? (
            <button
              type="button"
              className="hover:text-destructive"
              disabled={unlink.isPending}
              aria-label={t("work.projects.monitors.remove_named", {
                name: monitor.name,
              })}
              onClick={() => setRemoving(monitor)}
            >
              <X className="size-3" />
            </button>
          ) : null}
        </Badge>
      ))}
      {canManage ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => setAdding(true)}
        >
          <Plus className="size-4" />
          {t("work.projects.monitors.add")}
        </Button>
      ) : null}
      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("work.projects.monitors.add")}</DialogTitle>
            <DialogDescription>
              {t("work.projects.monitors.description", { name })}
            </DialogDescription>
          </DialogHeader>
          {adding ? (
            <LinkMonitorForm
              project={project}
              environment={environment}
              onClose={() => setAdding(false)}
            />
          ) : null}
        </DialogContent>
      </Dialog>
      <ConfirmDialog
        open={Boolean(removing)}
        title={t("work.projects.monitors.remove_confirm_title", {
          name: removing?.name ?? "",
        })}
        description={t("work.projects.monitors.remove_confirm_description")}
        confirmLabel={t("work.projects.monitors.remove_confirm")}
        isPending={unlink.isPending}
        onCancel={() => setRemoving(null)}
        onConfirm={() => {
          if (!removing) return;
          unlink.mutate(removing.uuid, { onSettled: () => setRemoving(null) });
        }}
      />
    </div>
  );
}
