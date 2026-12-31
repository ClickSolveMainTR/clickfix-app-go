"use client";

import { ArrowRight, X } from "lucide-react";
import { useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useDepartmentOptions } from "@/features/departments/hooks/use-departments";
import { ItemChip } from "@/features/work/components/task-parts";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import { useSearchProjects } from "@/features/work/hooks/use-projects";
import {
  useRequestTargets,
  useSetRequestTarget,
} from "@/features/work/hooks/use-requests";
import type { WorkRequestRule } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const keyOf = ({ category, department }: WorkRequestRule) =>
  category ? `category:${category.uuid}` : `department:${department?.uuid}`;

/** The rule of "category:uuid" or "department:uuid". */
function ruleOf(key: string, project_uuid: string | null) {
  const [kind, uuid] = key.split(":");
  return kind === "category"
    ? { category_uuid: uuid, project_uuid }
    : { department_uuid: uuid, project_uuid };
}

/** In which project a task from a request of this one is opened (TMS-51). */
export function RequestTargetsCard({
  project,
  canEdit,
}: {
  project: string;
  canEdit: boolean;
}) {
  const { t } = useLocale();
  const query = useRequestTargets(project);
  const set = useSetRequestTarget(project);
  const categories =
    useWorkConfig({ type: "project", uuid: project }).data?.request_categories
      .items ?? [];
  const departments = useDepartmentOptions().options;
  const search = useSearchProjects();
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [removing, setRemoving] = useState<{
    key: string;
    name: string;
  } | null>(null);
  const rules = query.data ?? [];
  const taken = new Set(rules.map(keyOf));
  const groups = [
    {
      label: t("work.request_targets.categories"),
      items: categories.map(({ uuid, name }) => ({
        key: `category:${uuid}`,
        name,
      })),
    },
    {
      label: t("work.request_targets.departments"),
      items: departments.map(({ value, label }) => ({
        key: `department:${value}`,
        name: label,
      })),
    },
  ]
    .map((group) => ({
      ...group,
      items: group.items.filter(({ key }) => !taken.has(key)),
    }))
    .filter((group) => group.items.length);

  return (
    <EntitySectionCard
      title={t("work.request_targets.title")}
      description={t("work.request_targets.description")}
      contentClassName="space-y-4"
    >
      {query.isError ? (
        <p role="alert" className="text-destructive text-sm">
          {t("work.request_targets.load_failed")}
        </p>
      ) : query.data && !rules.length ? (
        <p className="text-muted-foreground text-sm">
          {t("work.request_targets.empty")}
        </p>
      ) : null}
      {rules.length ? (
        <ul className="divide-y">
          {rules.map((rule) => {
            const item = rule.category ?? rule.department;
            const key = keyOf(rule);
            return (
              <li
                key={key}
                className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 first:pt-0 last:pb-0"
              >
                <span className="text-muted-foreground w-24 shrink-0 text-xs">
                  {t(
                    rule.category
                      ? "work.requests.fields.category"
                      : "work.requests.fields.department",
                  )}
                </span>
                {item ? <ItemChip item={item} /> : null}
                <ArrowRight className="text-muted-foreground size-4 shrink-0" />
                <span className="min-w-0 truncate text-sm">
                  {rule.project ? (
                    `${rule.project.key} · ${rule.project.name}`
                  ) : (
                    <span className="text-muted-foreground">
                      {t("work.request_targets.hidden")}
                    </span>
                  )}
                </span>
                {rule.archived ? (
                  <Badge variant="warning">
                    {t("work.request_targets.archived")}
                  </Badge>
                ) : null}
                {canEdit ? (
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="ms-auto size-7 shrink-0"
                    disabled={set.isPending}
                    aria-label={t("work.request_targets.remove", {
                      name: item?.name ?? "",
                    })}
                    onClick={() => setRemoving({ key, name: item?.name ?? "" })}
                  >
                    <X className="size-4" />
                  </Button>
                ) : null}
              </li>
            );
          })}
        </ul>
      ) : null}
      {canEdit && query.data && groups.length ? (
        <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
          <Select value={from} onValueChange={setFrom}>
            <SelectTrigger
              className="w-full sm:w-56"
              aria-label={t("work.request_targets.from")}
            >
              <SelectValue placeholder={t("work.request_targets.from")} />
            </SelectTrigger>
            <SelectContent>
              {groups.map((group) => (
                <SelectGroup key={group.label}>
                  <SelectLabel>{group.label}</SelectLabel>
                  {group.items.map(({ key, name }) => (
                    <SelectItem key={key} value={key}>
                      {name}
                    </SelectItem>
                  ))}
                </SelectGroup>
              ))}
            </SelectContent>
          </Select>
          <div className="min-w-0 flex-1">
            <AsyncCombobox
              value={to}
              onValueChange={setTo}
              loadOptions={search}
              placeholder={t("work.request_targets.to")}
            />
          </div>
          <Button
            type="button"
            disabled={!from || !to || set.isPending}
            onClick={() =>
              set.mutate(ruleOf(from, to), {
                onSuccess: () => {
                  setFrom("");
                  setTo("");
                },
              })
            }
          >
            {t("work.request_targets.add")}
          </Button>
        </div>
      ) : null}
      <ConfirmDialog
        open={Boolean(removing)}
        title={t("work.request_targets.remove", { name: removing?.name ?? "" })}
        description={t("work.request_targets.remove_description")}
        confirmLabel={t("work.request_targets.remove_confirm")}
        variant="destructive"
        isPending={set.isPending}
        onCancel={() => setRemoving(null)}
        onConfirm={() => {
          if (!removing) return;
          set.mutate(ruleOf(removing.key, null), {
            onSettled: () => setRemoving(null),
          });
        }}
      />
    </EntitySectionCard>
  );
}
