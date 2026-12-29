"use client";

import { History, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Switch } from "@/components/ui/switch";
import { AutomationDialog } from "@/features/work/components/automation-dialog";
import { TaskLink } from "@/features/work/components/task-parts";
import {
  useAutomationRuns,
  useAutomations,
  useDeleteAutomation,
  useToggleAutomation,
} from "@/features/work/hooks/use-automations";
import {
  AUTOMATION_FIELDS,
  actionNeeds,
  conditionRows,
  needsValue,
} from "@/features/work/lib/automation";
import type {
  WorkAutomation,
  WorkAutomationScope,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { datetime, relativeDatetime } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

type Translate = ReturnType<typeof useLocale>["t"];

/** What a rule does, in words: [trigger and conditions, actions]. */
function describe(rule: WorkAutomation, t: Translate): [string, string] {
  const person = (uuid?: string) => {
    const known = rule.people.find((item) => item.uuid === uuid);
    return known
      ? `${known.name} ${known.surname}`.trim()
      : t("work.automations.gone_person");
  };
  const rows = conditionRows(rule.conditions);
  const conditions = rows?.map(({ field, operator, value }) => {
    const kind = AUTOMATION_FIELDS[field]?.kind;
    const shown = !needsValue(operator)
      ? ""
      : kind === "person"
        ? person(value)
        : kind === "category"
          ? t(`work.config.categories.${value}`)
          : kind === "event"
            ? t(`work.automations.events.${value.replace(".", "_")}`)
            : kind === "boolean"
              ? t(`workflows.condition.${value === "true" ? "yes" : "no"}`)
              : value;
    return [
      t(`work.automations.fields.${field}`),
      t(`workflows.operators.${operator}`),
      shown,
    ]
      .filter(Boolean)
      .join(" ");
  });
  const joiner = t(`work.automations.${rule.conditions.any ? "or" : "and"}`);
  const actions = rule.actions.map((action) => {
    const needs = actionNeeds(action.type);
    const target = needs.person
      ? person(action.target_uuid)
      : needs.item
        ? action.value
        : action.content;
    return `${t(`work.automations.actions.${action.type}`)}: ${target}`;
  });
  return [
    [
      t(`work.automations.triggers.${rule.trigger.slice(10)}`),
      conditions
        ? conditions.join(` ${joiner} `)
        : t("work.automations.custom_conditions"),
    ]
      .filter(Boolean)
      .join(" · "),
    actions.join(" · "),
  ];
}

/**
 * Automation rules of a project or a department (TMS-28). A project also shows
 * the rules of its department. Shown to managers only: others get nothing.
 */
export function AutomationsCard({
  scope,
  readOnly = false,
}: {
  scope: WorkAutomationScope;
  /** An archived project. */
  readOnly?: boolean;
}) {
  const { t } = useLocale();
  const query = useAutomations(scope);
  const toggle = useToggleAutomation();
  const remove = useDeleteAutomation();
  const [editing, setEditing] = useState<WorkAutomation | "new" | null>(null);
  const [deleting, setDeleting] = useState<WorkAutomation | null>(null);
  const [runsOf, setRunsOf] = useState<WorkAutomation | null>(null);
  const rules = query.data;

  if (isApiError(query.error) && query.error.isForbidden) return null;
  return (
    <EntitySectionCard
      title={t("work.automations.title")}
      description={t(`work.automations.description_${scope.type}`)}
      actions={
        rules && !readOnly ? (
          <Button type="button" size="sm" onClick={() => setEditing("new")}>
            <Plus className="size-4" />
            {t("work.automations.add")}
          </Button>
        ) : null
      }
    >
      {query.isError && !rules ? (
        <ErrorState
          title={t("common.error_generic")}
          description={t("work.automations.load_failed")}
          onRetry={() => void query.refetch()}
          retryLabel={t("common.retry")}
        />
      ) : !rules ? (
        <Loading label={t("common.loading")} />
      ) : rules.length === 0 ? (
        <p className="text-muted-foreground text-sm">
          {t("work.automations.empty")}
        </p>
      ) : (
        <ul className="divide-y">
          {rules.map((rule) => {
            const [when, then] = describe(rule, t);
            const locked = readOnly || !rule.can_edit;
            return (
              <li
                key={rule.uuid}
                className="flex flex-wrap items-start gap-3 py-3 first:pt-0 last:pb-0"
              >
                <Switch
                  className="mt-0.5"
                  checked={rule.enabled}
                  disabled={locked || toggle.isPending}
                  aria-label={t("work.automations.toggle", { name: rule.name })}
                  onCheckedChange={(enabled) =>
                    toggle.mutate({ rule: rule.uuid, enabled })
                  }
                />
                <div className="min-w-0 flex-1 space-y-1">
                  <div className="flex flex-wrap items-center gap-2 text-sm font-medium break-words">
                    {rule.name}
                    {rule.scope.type !== scope.type ? (
                      <Badge variant="secondary">
                        {t("work.automations.from_department", {
                          name: rule.scope.name,
                        })}
                      </Badge>
                    ) : null}
                    {rule.paused ? (
                      <Badge variant="warning">
                        {t("work.automations.paused")}
                      </Badge>
                    ) : null}
                  </div>
                  <p className="text-sm break-words">{when}</p>
                  <p className="text-sm break-words">→ {then}</p>
                  <p className="text-muted-foreground text-xs">
                    {rule.paused
                      ? t("work.automations.paused_hint")
                      : t("work.automations.runs_as", {
                          name: `${rule.owner.name} ${rule.owner.surname}`.trim(),
                        })}
                  </p>
                </div>
                {rule.can_edit ? (
                  <div className="flex gap-1">
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      aria-label={t("work.automations.show_runs", {
                        name: rule.name,
                      })}
                      onClick={() => setRunsOf(rule)}
                    >
                      <History className="size-4" />
                    </Button>
                    {readOnly ? null : (
                      <>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon"
                          aria-label={t("work.automations.edit", {
                            name: rule.name,
                          })}
                          onClick={() => setEditing(rule)}
                        >
                          <Pencil className="size-4" />
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon"
                          aria-label={t("work.automations.delete", {
                            name: rule.name,
                          })}
                          onClick={() => setDeleting(rule)}
                        >
                          <Trash2 className="size-4" />
                        </Button>
                      </>
                    )}
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
      {editing ? (
        <AutomationDialog
          // A manager of both edits a department rule with its own lists.
          scope={editing === "new" ? scope : editing.scope}
          rule={editing === "new" ? undefined : editing}
          onClose={() => setEditing(null)}
        />
      ) : null}
      {runsOf ? (
        <RunsDialog rule={runsOf} onClose={() => setRunsOf(null)} />
      ) : null}
      <ConfirmDialog
        open={Boolean(deleting)}
        title={t("work.automations.delete_title")}
        description={t("work.automations.delete_text", {
          name: deleting?.name ?? "",
        })}
        confirmLabel={t("common.delete")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setDeleting(null)}
        onConfirm={() => {
          if (deleting)
            remove.mutate(deleting.uuid, {
              onSettled: () => setDeleting(null),
            });
        }}
      />
    </EntitySectionCard>
  );
}

/** The last times a rule matched, and why it could not finish. */
function RunsDialog({
  rule,
  onClose,
}: {
  rule: WorkAutomation;
  onClose: () => void;
}) {
  const { t, locale } = useLocale();
  const { data: runs, isError } = useAutomationRuns(rule.uuid);
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("work.automations.runs_title")}</DialogTitle>
          <DialogDescription>{rule.name}</DialogDescription>
        </DialogHeader>
        {isError && !runs ? (
          <p className="text-sm">{t("work.automations.load_failed")}</p>
        ) : !runs ? (
          <Loading label={t("common.loading")} />
        ) : runs.length === 0 ? (
          <p className="text-muted-foreground text-sm">
            {t("work.automations.no_runs")}
          </p>
        ) : (
          <ul className="divide-y">
            {runs.map((run) => (
              <li key={run.uuid} className="space-y-1 py-2">
                <div className="flex items-center gap-2">
                  <div className="flex min-w-0 flex-1">
                    {run.task ? (
                      <TaskLink task={run.task} />
                    ) : (
                      <span className="text-muted-foreground text-sm">
                        {t("work.automations.hidden_task")}
                      </span>
                    )}
                  </div>
                  <span
                    className="text-muted-foreground text-xs"
                    title={datetime(run.created_at, undefined, locale)}
                  >
                    {relativeDatetime(run.created_at, locale)}
                  </span>
                  <Badge
                    variant={run.status === "failed" ? "danger" : "secondary"}
                  >
                    {t(`work.automations.status.${run.status}`)}
                  </Badge>
                </div>
                {run.error ? (
                  <p className="text-muted-foreground text-sm">
                    {t(`work.automations.run_errors.${run.error}`)}
                  </p>
                ) : null}
              </li>
            ))}
          </ul>
        )}
      </DialogContent>
    </Dialog>
  );
}
