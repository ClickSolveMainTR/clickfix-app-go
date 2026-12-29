"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  goalsService,
  type GoalLink,
} from "@/features/work/services/goals.service";
import type { WorkGoalInput } from "@/features/work/types";
import { appToast } from "@/providers/toast-provider";

const goalKeys = {
  all: (slug: string) => ["tenant", slug, "work", "goals"] as const,
  list: (slug: string) => [...goalKeys.all(slug), "list"] as const,
  detail: (slug: string, uuid: string) =>
    [...goalKeys.all(slug), "detail", uuid] as const,
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

export function useGoals() {
  const slug = useSlug();
  return useQuery({
    queryKey: goalKeys.list(slug),
    queryFn: () => goalsService.list(slug),
    enabled: Boolean(slug),
    // Progress changes with the tasks, which are edited on other screens.
    refetchOnMount: "always",
  });
}

export function useGoal(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: goalKeys.detail(slug, uuid),
    queryFn: () => goalsService.get(slug, uuid),
    enabled: Boolean(slug && uuid),
    refetchOnMount: "always",
  });
}

/** A change shows in every goal above, so all of them are read again. */
function useGoalMutation<T, R = unknown>(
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
      queryClient.invalidateQueries({ queryKey: goalKeys.all(slug) }),
  });
}

/** Creates a goal, or changes `goal`. The form shows errors. */
export const useSaveGoal = () =>
  useGoalMutation(
    (slug, input: { goal?: string; body: WorkGoalInput }) =>
      input.goal
        ? goalsService.update(slug, input.goal, input.body)
        : goalsService.create(slug, input.body),
    { toast: false },
  );

export const useDeleteGoal = () =>
  useGoalMutation((slug, uuid: string) => goalsService.remove(slug, uuid));

export const useLinkGoalTask = () =>
  useGoalMutation((slug, input: GoalLink) => goalsService.setTask(slug, input));

export const useLinkGoalMilestone = () =>
  useGoalMutation((slug, input: GoalLink) =>
    goalsService.setMilestone(slug, input),
  );
