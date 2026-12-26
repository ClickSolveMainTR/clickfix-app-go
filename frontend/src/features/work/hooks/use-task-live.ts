"use client";

import { RealtimeChannels } from "@/lib/realtime";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { tasksKeys } from "@/features/work/hooks/use-tasks";
import { useWorkLive } from "@/features/work/hooks/use-work-live";

/**
 * Reads a task screen again when the task, its subtasks, comments or files
 * change elsewhere, and after a lost connection (TMS-17).
 *
 * The screen also names other tasks: the parent, the dependencies and what is
 * further down the tree. Their changes come through the channel of `project`;
 * leave it out for who does not see the project.
 */
export function useTaskLive(uuid: string, project?: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  useWorkLive(
    active?.uuid ? RealtimeChannels.workTask(active.uuid, uuid) : null,
    [tasksKeys.all(slug)],
    { events: ["work.task.changed"] },
  );
  useWorkLive(
    active?.uuid && project
      ? RealtimeChannels.workProject(active.uuid, project)
      : null,
    [tasksKeys.detail(slug, uuid), [...tasksKeys.all(slug), "subtasks"]],
    {
      events: ["work.tasks.changed"],
      // The task itself is announced on its own channel.
      onEvent: (message) =>
        (message.data as { task_uuid?: string } | null)?.task_uuid !== uuid,
    },
  );
}

/** The same for the task list of a project. */
export function useProjectTasksLive(project: string) {
  const { active } = useActiveOrganization();
  useWorkLive(
    active?.uuid ? RealtimeChannels.workProject(active.uuid, project) : null,
    [[...tasksKeys.all(active?.slug ?? ""), "list", project]],
    { events: ["work.tasks.changed"] },
  );
}
