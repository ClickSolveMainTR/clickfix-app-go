"use client";

import { X } from "lucide-react";
import { useState } from "react";

import { EntitySectionCard } from "@/components/entity";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
import { ItemChip, TaskLink } from "@/features/work/components/task-parts";
import {
  useSearchTasks,
  useTaskMutation,
} from "@/features/work/hooks/use-tasks";
import { tasksService } from "@/features/work/services/tasks.service";
import type {
  WorkTaskDependencyType,
  WorkTaskDetail,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const TYPES = ["blocked_by", "blocks"] as const;

/** Tasks this one waits for, and tasks that wait for it (TMS-23). */
export function TaskDependenciesCard({ task }: { task: WorkTaskDetail }) {
  const { t } = useLocale();
  const search = useSearchTasks(task.project.uuid, [
    task.uuid,
    ...task.blocked_by.map((other) => other.uuid),
    ...task.blocks.map((other) => other.uuid),
  ]);
  // A new picker after each choice, so that it is empty again.
  const [round, setRound] = useState(0);
  const add = useTaskMutation(
    (slug, input: { other: string; type: WorkTaskDependencyType }) =>
      tasksService.addDependency(slug, task.uuid, input.other, input.type),
  );
  const remove = useTaskMutation((slug, other: string) =>
    tasksService.removeDependency(slug, task.uuid, other),
  );
  const busy = add.isPending || remove.isPending;

  return (
    <EntitySectionCard
      title={t("work.tasks.dependencies_title")}
      contentClassName="grid gap-6 md:grid-cols-2"
    >
      {TYPES.map((type) => (
        <div key={type} className="min-w-0 space-y-2">
          <h3 className="text-sm font-medium">
            {t(`work.tasks.dependencies.${type}`)}
          </h3>
          {task[type].length ? (
            <ul className="space-y-1">
              {task[type].map((other) => (
                <li
                  key={other.uuid}
                  className="flex min-w-0 items-center gap-2"
                >
                  <TaskLink task={other} />
                  <span className="ms-auto shrink-0">
                    <ItemChip item={other.status} />
                  </span>
                  {task.can_edit ? (
                    <Button
                      type="button"
                      size="icon"
                      variant="ghost"
                      className="size-7 shrink-0"
                      disabled={busy}
                      aria-label={t("work.tasks.actions.remove_dependency", {
                        code: other.code,
                      })}
                      onClick={() => remove.mutate(other.uuid)}
                    >
                      <X className="size-4" />
                    </Button>
                  ) : null}
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-muted-foreground text-sm">
              {t("work.tasks.no_dependencies")}
            </p>
          )}
          {task.can_edit ? (
            <AsyncCombobox
              key={round}
              loadOptions={search}
              placeholder={t("work.tasks.actions.add_dependency")}
              disabled={busy}
              onValueChange={(other) => {
                if (!other) return;
                add.mutate(
                  { other, type },
                  { onSettled: () => setRound((now) => now + 1) },
                );
              }}
            />
          ) : null}
        </div>
      ))}
    </EntitySectionCard>
  );
}
