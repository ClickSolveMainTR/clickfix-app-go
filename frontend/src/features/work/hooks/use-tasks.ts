"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { projectsKeys } from "@/features/work/hooks/use-projects";
import { tasksService } from "@/features/work/services/tasks.service";
import type { WorkTaskInput } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Opens a task. Errors are left to the form, which shows them by field. */
export function useCreateTask(project: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkTaskInput) =>
      tasksService.create(slug, project, body),
    onSuccess: (task) => {
      appToast.success(t("work.tasks.toast.created", { code: task.code }));
      // The first task fixes the key of the project.
      void queryClient.invalidateQueries({
        queryKey: projectsKeys.detail(slug, project),
      });
    },
  });
}
