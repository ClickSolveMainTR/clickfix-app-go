"use client";

import { ChevronDown, ChevronRight, Plus } from "lucide-react";
import { useState } from "react";

import { EntitySectionCard } from "@/components/entity";
import { Button } from "@/components/ui/button";
import { TaskCreateDialog } from "@/features/work/components/task-create-dialog";
import {
  ItemChip,
  PagedList,
  TaskLink,
} from "@/features/work/components/task-parts";
import { useSubtasks } from "@/features/work/hooks/use-tasks";
import type {
  WorkProjectDetail,
  WorkTask,
  WorkTaskDetail,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

function Branch({ project, parent }: { project: string; parent: string }) {
  const { t } = useLocale();
  const { query, items } = useSubtasks(project, parent);
  return (
    <PagedList
      query={query}
      empty={items.length ? null : t("work.tasks.no_subtasks")}
    >
      <ul className="space-y-1">
        {items.map((task) => (
          <Node key={task.uuid} project={project} task={task} />
        ))}
      </ul>
    </PagedList>
  );
}

/** One task of the tree; what is below it loads when it is opened. */
function Node({ project, task }: { project: string; task: WorkTask }) {
  const { t } = useLocale();
  const [open, setOpen] = useState(false);
  const Chevron = open ? ChevronDown : ChevronRight;
  return (
    <li>
      <div className="flex min-w-0 items-center gap-2 py-1">
        {task.subtasks ? (
          <Button
            type="button"
            size="icon"
            variant="ghost"
            className="size-6 shrink-0"
            aria-expanded={open}
            aria-label={t("work.tasks.toggle_subtasks", { code: task.code })}
            onClick={() => setOpen((now) => !now)}
          >
            <Chevron className="size-4" />
          </Button>
        ) : (
          <span className="size-6 shrink-0" />
        )}
        <TaskLink task={task} />
        <span className="ms-auto flex shrink-0 items-center gap-3">
          {task.assignee ? (
            <span className="text-muted-foreground hidden text-sm sm:inline">
              {task.assignee.name} {task.assignee.surname}
            </span>
          ) : null}
          <ItemChip item={task.status} />
        </span>
      </div>
      {open ? (
        <div className="ms-3 border-s ps-3">
          <Branch project={project} parent={task.uuid} />
        </div>
      ) : null}
    </li>
  );
}

export function TaskSubtasksCard({
  task,
  project,
}: {
  task: WorkTaskDetail;
  project?: WorkProjectDetail;
}) {
  const { t } = useLocale();
  const [creating, setCreating] = useState(false);
  return (
    <EntitySectionCard
      title={t("work.tasks.subtasks_title")}
      badge={task.subtasks || undefined}
      actions={
        task.can_edit && project ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setCreating(true)}
          >
            <Plus className="size-4" />
            {t("work.tasks.actions.add_subtask")}
          </Button>
        ) : null
      }
    >
      <Branch project={task.project.uuid} parent={task.uuid} />
      {creating && project ? (
        <TaskCreateDialog
          project={project}
          parent={task}
          onClose={() => setCreating(false)}
        />
      ) : null}
    </EntitySectionCard>
  );
}
