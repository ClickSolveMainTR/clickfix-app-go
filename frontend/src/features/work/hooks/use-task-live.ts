"use client";

import { RealtimeChannels } from "@/lib/realtime";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { tasksKeys } from "@/features/work/hooks/use-tasks";
import { useWorkLive } from "@/features/work/hooks/use-work-live";

/**
 * Reads a task screen again when the task, its subtasks, comments or files
 * change elsewhere, and after a lost connection (TMS-17).
 */
export function useTaskLive(uuid: string) {
  const { active } = useActiveOrganization();
  useWorkLive(
    active?.uuid ? RealtimeChannels.workTask(active.uuid, uuid) : null,
    [tasksKeys.all(active?.slug ?? "")],
    { events: ["work.task.changed"] },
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
