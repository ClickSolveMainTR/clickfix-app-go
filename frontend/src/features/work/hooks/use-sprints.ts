"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { sprintsService } from "@/features/work/services/sprints.service";
import type { WorkSprintCreate } from "@/features/work/types";
import { appToast } from "@/providers/toast-provider";

const sprintKeys = {
  all: (slug: string) => ["tenant", slug, "work", "sprints"] as const,
  list: (slug: string, project: string) =>
    [...sprintKeys.all(slug), "list", project] as const,
  detail: (slug: string, uuid: string) =>
    [...sprintKeys.all(slug), "detail", uuid] as const,
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

export function useSprints(project: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: sprintKeys.list(slug, project),
    queryFn: () => sprintsService.list(slug, project),
    enabled: Boolean(slug),
  });
}

export function useSprint(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: sprintKeys.detail(slug, uuid),
    queryFn: () => sprintsService.get(slug, uuid),
    enabled: Boolean(slug && uuid),
    // Statuses change on other screens.
    refetchOnMount: "always",
  });
}

/** A change can move tasks between sprints, so all of them are read again. */
function useSprintMutation<T, R = unknown>(
  run: (slug: string, input: T) => Promise<R>,
  { toast = true } = {},
) {
  const slug = useSlug();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: T) => run(slug, input),
    onError: toast
      ? (error: Error) => appToast.error(error.message)
      : undefined,
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: sprintKeys.all(slug) }),
  });
}

/** Creates a sprint of `project`, or changes `sprint`. The form shows errors. */
export const useSaveSprint = () =>
  useSprintMutation(
    (
      slug,
      input: { project: string; sprint?: string; body: WorkSprintCreate },
    ) =>
      input.sprint
        ? sprintsService.update(slug, input.sprint, input.body)
        : sprintsService.create(slug, input.project, input.body),
    { toast: false },
  );

export const useStartSprint = () =>
  useSprintMutation((slug, uuid: string) => sprintsService.start(slug, uuid));

export const useDeleteSprint = () =>
  useSprintMutation((slug, uuid: string) => sprintsService.remove(slug, uuid));

export const useCloseSprint = () =>
  useSprintMutation((slug, input: { uuid: string; toBacklog: boolean }) =>
    sprintsService.close(slug, input.uuid, input.toBacklog),
  );

export const useSetTaskSprint = () =>
  useSprintMutation((slug, input: { task: string; sprint: string | null }) =>
    sprintsService.setTask(slug, input.task, input.sprint),
  );
