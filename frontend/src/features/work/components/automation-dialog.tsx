"use client";

import { Plus, Trash2 } from "lucide-react";
import { useId, useState } from "react";

import { AsyncCombobox } from "@/components/ui/async-combobox";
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
import { Textarea } from "@/components/ui/textarea";
import { useSaveAutomation } from "@/features/work/hooks/use-automations";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import { useProjectPeople } from "@/features/work/hooks/use-tasks";
import {
  AUTOMATION_ACTIONS,
  AUTOMATION_FIELDS,
  AUTOMATION_LIMITS,
  AUTOMATION_TRIGGERS,
  EXTERNAL_EVENTS,
  actionNeeds,
  automationErrorKey,
  draftProblem,
  emptyDraft,
  needsValue,
  newAction,
  newCondition,
  toDraft,
  toInput,
  type ActionRow,
  type AutomationDraft,
  type ConditionRow,
} from "@/features/work/lib/automation";
import type {
  WorkAutomation,
  WorkAutomationScope,
  WorkConfig,
} from "@/features/work/types";
import { FieldSelect } from "@/features/workflows/components/field-select";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const CATEGORIES = ["todo", "in_progress", "in_review", "done", "cancelled"];

type Options = { value: string; label: string }[];
type Lists = {
  names: (kind: "status" | "priority" | "label", current: string) => Options;
  people: (q: string) => Promise<Options>;
  known: Options;
};

/** Names of the items a rule can use, with the current one if it is gone. */
function itemNames(
  config: WorkConfig | undefined,
  kind: "status" | "priority" | "label",
  current: string,
): Options {
  const set =
    kind === "status"
      ? config?.statuses
      : kind === "priority"
        ? config?.priorities
        : config?.labels;
  const names = (set?.items ?? []).map((item) => item.name);
  if (current && !names.includes(current)) names.unshift(current);
  return names.map((name) => ({ value: name, label: name }));
}

/** Creates an automation rule, or changes one (TMS-28). */
export function AutomationDialog({
  scope,
  rule,
  onClose,
}: {
  scope: WorkAutomationScope;
  rule?: WorkAutomation;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const id = useId();
  const [draft, setDraft] = useState<AutomationDraft>(() =>
    rule ? toDraft(rule) : emptyDraft(),
  );
  const save = useSaveAutomation();
  const config = useWorkConfig(scope).data;
  const lists: Lists = {
    names: (kind, current) => itemNames(config, kind, current),
    people: useProjectPeople(scope.type === "project" ? scope.uuid : null),
    known: (rule?.people ?? []).map((person) => ({
      value: person.uuid,
      label: `${person.name} ${person.surname}`.trim(),
    })),
  };
  const patch = (next: Partial<AutomationDraft>) =>
    setDraft((now) => ({ ...now, ...next }));
  const triggers = AUTOMATION_TRIGGERS.includes(draft.trigger)
    ? AUTOMATION_TRIGGERS
    : [...AUTOMATION_TRIGGERS, draft.trigger];
  const conditions = draft.conditions;

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    const problem = draftProblem(draft);
    if (problem) {
      appToast.error(t(problem));
      return;
    }
    try {
      await save.mutateAsync({
        scope,
        rule: rule?.uuid,
        body: toInput(draft, rule?.conditions),
      });
      onClose();
    } catch (failure) {
      const known = isApiError(failure)
        ? automationErrorKey(failure.details)
        : null;
      appToast.error(
        known
          ? t(known)
          : failure instanceof Error
            ? failure.message
            : t("common.error_generic"),
      );
    }
  };

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>
            {t(
              rule
                ? "work.automations.edit_title"
                : "work.automations.add_title",
            )}
          </DialogTitle>
          <DialogDescription>
            {t("work.automations.dialog_hint")}
          </DialogDescription>
        </DialogHeader>
        <form className="space-y-5" onSubmit={submit} noValidate>
          <div className="space-y-1.5">
            <Label htmlFor={`${id}-name`}>
              {t("work.automations.form.name")}
            </Label>
            <Input
              id={`${id}-name`}
              value={draft.name}
              maxLength={AUTOMATION_LIMITS.name}
              placeholder={t("work.automations.form.name_placeholder")}
              onChange={(event) => patch({ name: event.target.value })}
            />
          </div>

          <div className="space-y-1.5">
            <Label htmlFor={`${id}-trigger`}>
              {t("work.automations.form.trigger")}
            </Label>
            <FieldSelect
              id={`${id}-trigger`}
              value={draft.trigger}
              onChange={(value) =>
                patch({ trigger: value as AutomationDraft["trigger"] })
              }
              options={triggers.map((value) => ({
                value,
                label: t(`work.automations.triggers.${value.slice(10)}`),
              }))}
            />
          </div>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">
              {t("work.automations.form.conditions")}
            </legend>
            {conditions === null ? (
              <p className="text-muted-foreground text-sm">
                {t("work.automations.form.conditions_kept")}
              </p>
            ) : (
              <>
                {conditions.length > 1 ? (
                  <FieldSelect
                    value={draft.match}
                    ariaLabel={t("work.automations.form.match")}
                    className="w-auto"
                    onChange={(value) =>
                      patch({ match: value as AutomationDraft["match"] })
                    }
                    options={(["all", "any"] as const).map((value) => ({
                      value,
                      label: t(`work.automations.form.match_${value}`),
                    }))}
                  />
                ) : null}
                {conditions.length === 0 ? (
                  <p className="text-muted-foreground text-sm">
                    {t("work.automations.form.no_conditions")}
                  </p>
                ) : null}
                {conditions.map((row, index) => (
                  <ConditionFields
                    key={row.key}
                    row={row}
                    lists={lists}
                    onChange={(next) =>
                      patch({
                        conditions: conditions.map((item, i) =>
                          i === index ? next : item,
                        ),
                      })
                    }
                    onRemove={() =>
                      patch({
                        conditions: conditions.filter((_, i) => i !== index),
                      })
                    }
                  />
                ))}
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() =>
                    patch({
                      conditions: [...conditions, newCondition("labels")],
                    })
                  }
                >
                  <Plus className="size-4" />
                  {t("work.automations.form.add_condition")}
                </Button>
              </>
            )}
          </fieldset>

          <fieldset className="space-y-2">
            <legend className="text-sm font-medium">
              {t("work.automations.form.actions")}
            </legend>
            {draft.actions.map((row, index) => (
              <ActionFields
                key={row.key}
                row={row}
                lists={lists}
                onChange={(next) =>
                  patch({
                    actions: draft.actions.map((item, i) =>
                      i === index ? next : item,
                    ),
                  })
                }
                onRemove={
                  draft.actions.length > 1
                    ? () =>
                        patch({
                          actions: draft.actions.filter((_, i) => i !== index),
                        })
                    : undefined
                }
              />
            ))}
            {draft.actions.length < AUTOMATION_LIMITS.actions ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() =>
                  patch({ actions: [...draft.actions, newAction("add_label")] })
                }
              >
                <Plus className="size-4" />
                {t("work.automations.form.add_action")}
              </Button>
            ) : null}
          </fieldset>

          <p className="text-muted-foreground text-sm">
            {t("work.automations.form.rights_hint")}
          </p>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t("form.cancel")}
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {t("common.save")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function RemoveButton({
  label,
  onRemove,
}: {
  label: string;
  onRemove: () => void;
}) {
  return (
    <Button
      type="button"
      size="icon"
      variant="ghost"
      className="shrink-0"
      aria-label={label}
      onClick={onRemove}
    >
      <Trash2 className="size-4" />
    </Button>
  );
}

function PersonSelect({
  value,
  lists,
  onChange,
}: {
  value: string;
  lists: Lists;
  onChange: (value: string) => void;
}) {
  const { t } = useLocale();
  return (
    <AsyncCombobox
      value={value}
      initialOptions={lists.known}
      loadOptions={lists.people}
      placeholder={t("work.tasks.fields.assignee_placeholder")}
      onValueChange={onChange}
    />
  );
}

function ConditionFields({
  row,
  lists,
  onChange,
  onRemove,
}: {
  row: ConditionRow;
  lists: Lists;
  onChange: (row: ConditionRow) => void;
  onRemove: () => void;
}) {
  const { t } = useLocale();
  const field = AUTOMATION_FIELDS[row.field];
  if (!field) return null;
  const { kind, operators } = field;
  const label = t("workflows.condition.value");
  const setValue = (value: string) => onChange({ ...row, value });
  const options: Options | null =
    kind === "category"
      ? CATEGORIES.map((value) => ({
          value,
          label: t(`work.config.categories.${value}`),
        }))
      : kind === "event"
        ? EXTERNAL_EVENTS.map((value) => ({
            value,
            label: t(`work.automations.events.${value.replace(".", "_")}`),
          }))
        : kind === "boolean"
          ? [
              { value: "true", label: t("workflows.condition.yes") },
              { value: "false", label: t("workflows.condition.no") },
            ]
          : kind === "label" || kind === "status" || kind === "priority"
            ? lists.names(kind, row.value)
            : null;
  return (
    <div className="flex items-start gap-2 rounded-md border p-2">
      <div className="grid min-w-0 flex-1 gap-2 sm:grid-cols-3">
        <FieldSelect
          value={row.field}
          ariaLabel={t("workflows.condition.field")}
          onChange={(value) =>
            onChange({ ...newCondition(value), key: row.key })
          }
          options={Object.keys(AUTOMATION_FIELDS).map((value) => ({
            value,
            label: t(`work.automations.fields.${value}`),
          }))}
        />
        <FieldSelect
          value={row.operator}
          ariaLabel={t("workflows.condition.operator")}
          onChange={(value) =>
            onChange({ ...row, operator: value as ConditionRow["operator"] })
          }
          options={operators.map((value) => ({
            value,
            label: t(`workflows.operators.${value}`),
          }))}
        />
        {!needsValue(row.operator) ? null : options ? (
          <FieldSelect
            value={row.value}
            ariaLabel={label}
            placeholder={t("work.automations.form.choose")}
            onChange={setValue}
            options={options}
          />
        ) : kind === "person" ? (
          <PersonSelect value={row.value} lists={lists} onChange={setValue} />
        ) : (
          <Input
            value={row.value}
            aria-label={label}
            inputMode={kind === "number" ? "numeric" : undefined}
            onChange={(event) => setValue(event.target.value)}
          />
        )}
      </div>
      <RemoveButton
        label={t("workflows.condition.remove_rule")}
        onRemove={onRemove}
      />
    </div>
  );
}

function ActionFields({
  row,
  lists,
  onChange,
  onRemove,
}: {
  row: ActionRow;
  lists: Lists;
  onChange: (row: ActionRow) => void;
  onRemove?: () => void;
}) {
  const { t } = useLocale();
  const needs = actionNeeds(row.type);
  return (
    <div className="flex items-start gap-2 rounded-md border p-2">
      <div className="grid min-w-0 flex-1 gap-2 sm:grid-cols-2">
        <FieldSelect
          value={row.type}
          ariaLabel={t("work.automations.form.action")}
          onChange={(value) =>
            onChange({
              ...newAction(value as ActionRow["type"]),
              key: row.key,
              content: row.content,
              person: row.person,
            })
          }
          options={AUTOMATION_ACTIONS.map((value) => ({
            value,
            label: t(`work.automations.actions.${value}`),
          }))}
        />
        {needs.item ? (
          <FieldSelect
            value={row.value}
            ariaLabel={t("workflows.condition.value")}
            placeholder={t("work.automations.form.choose")}
            onChange={(value) => onChange({ ...row, value })}
            options={lists.names(needs.item, row.value)}
          />
        ) : null}
        {needs.person ? (
          <PersonSelect
            value={row.person}
            lists={lists}
            onChange={(person) => onChange({ ...row, person })}
          />
        ) : null}
        {needs.text ? (
          <Textarea
            className="sm:col-span-2"
            rows={2}
            value={row.content}
            maxLength={AUTOMATION_LIMITS.text}
            aria-label={t("work.automations.form.text")}
            placeholder={t("work.automations.form.text")}
            onChange={(event) =>
              onChange({ ...row, content: event.target.value })
            }
          />
        ) : null}
      </div>
      {onRemove ? (
        <RemoveButton
          label={t("work.automations.form.remove_action")}
          onRemove={onRemove}
        />
      ) : null}
    </div>
  );
}
