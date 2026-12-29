"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { timeService } from "@/features/work/services/time.service";
import { appToast } from "@/providers/toast-provider";

const timeKeys = {
  all: (slug: string) => ["tenant", slug, "work", "time"] as const,
  project: (slug: string, uuid: string) =>
    [...timeKeys.all(slug), "project", uuid] as const,
  task: (slug: string, uuid: string) =>
    [...timeKeys.all(slug), "task", uuid] as const,
  timer: (slug: string) => [...timeKeys.all(slug), "timer"] as const,
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

export function useProjectTime(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: timeKeys.project(slug, uuid),
    queryFn: () => timeService.project(slug, uuid),
    enabled: Boolean(slug),
  });
}

export function useTaskTime(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: timeKeys.task(slug, uuid),
    queryFn: () => timeService.task(slug, uuid),
    enabled: Boolean(slug),
  });
}

export function useRunningTimer() {
  const slug = useSlug();
  return useQuery({
    queryKey: timeKeys.timer(slug),
    queryFn: () => timeService.running(slug),
    enabled: Boolean(slug),
  });
}

/** Every change can move totals and the timer, so all time is read again. */
function useTimeMutation<T>(
  run: (slug: string, input: T) => Promise<unknown>,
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
      queryClient.invalidateQueries({ queryKey: timeKeys.all(slug) }),
  });
}

export const useStartTimer = () =>
  useTimeMutation((slug, task: string) => timeService.start(slug, task));

export const useStopTimer = () =>
  useTimeMutation<void>((slug) => timeService.stop(slug));

export const useDeleteTimeEntry = () =>
  useTimeMutation((slug, uuid: string) => timeService.remove(slug, uuid));

/** Adds an entry to `task`, or corrects `entry`. The form shows errors. */
export const useSaveTimeEntry = () =>
  useTimeMutation(
    (
      slug,
      input: {
        task: string;
        entry?: string;
        started_at: string;
        ended_at: string;
        note: string;
      },
    ) => {
      const { task, entry, ...body } = input;
      return entry
        ? timeService.update(slug, entry, body)
        : timeService.add(slug, task, body);
    },
    { toast: false },
  );
