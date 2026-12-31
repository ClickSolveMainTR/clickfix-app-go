"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { milestonesService } from "@/features/work/services/milestones.service";
import type { WorkMilestoneCreate } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const milestoneKeys = {
  all: (slug: string) => ["tenant", slug, "work", "milestones"] as const,
  list: (slug: string, project: string) =>
    [...milestoneKeys.all(slug), "list", project] as const,
  detail: (slug: string, uuid: string) =>
    [...milestoneKeys.all(slug), "detail", uuid] as const,
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

export function useMilestones(project: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: milestoneKeys.list(slug, project),
    queryFn: () => milestonesService.list(slug, project),
    enabled: Boolean(slug),
    // Progress changes with the tasks, which are edited on other screens.
    refetchOnMount: "always",
  });
}

export function useMilestone(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: milestoneKeys.detail(slug, uuid),
    queryFn: () => milestonesService.get(slug, uuid),
    enabled: Boolean(slug && uuid),
    refetchOnMount: "always",
  });
}

/** A task can move between milestones, so all of them are read again. */
function useMilestoneMutation<T, R = unknown>(
  run: (slug: string, input: T) => Promise<R>,
  { toast = true, success = "" } = {},
) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: T) => run(slug, input),
    onSuccess: () => {
      if (success) appToast.success(t(success));
    },
    onError: toast
      ? (error: Error) => appToast.error(error.message)
      : undefined,
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: milestoneKeys.all(slug) }),
  });
}

/** Creates a milestone of `project`, or changes `milestone`. The form shows errors. */
export const useSaveMilestone = () =>
  useMilestoneMutation(
    (
      slug,
      input: {
        project: string;
        milestone?: string;
        body: WorkMilestoneCreate;
      },
    ) =>
      input.milestone
        ? milestonesService.update(slug, input.milestone, input.body)
        : milestonesService.create(slug, input.project, input.body),
    { toast: false },
  );

export const useDeleteMilestone = () =>
  useMilestoneMutation(
    (slug, uuid: string) => milestonesService.remove(slug, uuid),
    { success: "work.milestones.toast.deleted" },
  );

export const useSetTaskMilestone = () =>
  useMilestoneMutation(
    (slug, input: { task: string; milestone: string | null }) =>
      milestonesService.setTask(slug, input.task, input.milestone),
  );
