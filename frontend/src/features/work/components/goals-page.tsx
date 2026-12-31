"use client";

import { Plus } from "lucide-react";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { EntityPage } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { GoalDialog } from "@/features/work/components/goal-dialog";
import { GoalPanel } from "@/features/work/components/goal-panel";
import { useGoals } from "@/features/work/hooks/use-goals";
import { goalTree } from "@/features/work/lib/goal-tree";
import type { WorkGoal } from "@/features/work/types";
import { date } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

type Editing = { goal?: WorkGoal; parent?: WorkGoal } | null;

/** `/work/goals`: the goal tree with its progress (TMS-34). */
export function GoalsPage() {
  const { t, locale } = useLocale();
  const query = useGoals();
  const [picked, setPicked] = useState("");
  const [editing, setEditing] = useState<Editing>(null);
  const list = query.data;
  const rows = goalTree(list?.items ?? []);
  const selected = list?.items.find((g) => g.uuid === picked) ?? rows[0]?.goal;

  return (
    <EntityPage
      title={t("work.goals.page_title")}
      description={t("work.goals.page_description")}
      permission={permissions.tenant.work.access}
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        { label: t("work.goals.page_title") },
      ]}
      actions={
        <Button type="button" size="sm" onClick={() => setEditing({})}>
          <Plus className="size-4" />
          {t("work.goals.actions.add")}
        </Button>
      }
    >
      {query.isError ? (
        <ErrorState
          title={t("work.goals.load_failed")}
          onRetry={() => void query.refetch()}
        />
      ) : !list ? (
        <Loading label={t("common.loading")} />
      ) : rows.length === 0 ? (
        <p className="text-muted-foreground text-sm">{t("work.goals.empty")}</p>
      ) : (
        <ul className="space-y-2">
          {rows.map(({ goal, depth }) => (
            <li key={goal.uuid} style={{ paddingLeft: `${depth * 1.5}rem` }}>
              <button
                type="button"
                aria-pressed={goal.uuid === selected?.uuid}
                onClick={() => setPicked(goal.uuid)}
                className={`hover:bg-muted/50 w-full space-y-2 rounded-lg border p-3 text-left ${
                  goal.uuid === selected?.uuid ? "border-primary" : ""
                }`}
              >
                <span className="flex flex-wrap items-center gap-2">
                  <span className="mr-auto font-medium break-words">
                    {goal.name}
                  </span>
                  <Badge variant="secondary">
                    {goal.project?.name ??
                      goal.department?.name ??
                      t("work.goals.scope.organization")}
                  </Badge>
                  {goal.due_date ? (
                    <span className="text-muted-foreground text-xs">
                      {date(goal.due_date, "d MMM yyyy", locale)}
                    </span>
                  ) : null}
                  <span className="text-sm tabular-nums">{goal.progress}%</span>
                </span>
                <Progress
                  value={goal.progress}
                  aria-label={t("work.goals.progress_label")}
                />
              </button>
            </li>
          ))}
        </ul>
      )}
      {selected ? (
        <GoalPanel
          key={selected.uuid}
          goal={selected}
          onAddBelow={() => setEditing({ parent: selected })}
          onEdit={() => setEditing({ goal: selected })}
        />
      ) : null}
      {editing ? (
        <GoalDialog
          {...editing}
          canCreateOrganization={list?.can_create_organization ?? false}
          onClose={() => setEditing(null)}
          onSaved={setPicked}
        />
      ) : null}
    </EntityPage>
  );
}
