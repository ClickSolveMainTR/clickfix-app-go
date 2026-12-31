"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { automationsService } from "@/features/work/services/automations.service";
import type {
  WorkAutomationInput,
  WorkAutomationScope,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const automationKeys = {
  all: (slug: string) => ["tenant", slug, "work", "automations"] as const,
  list: (slug: string, scope: WorkAutomationScope) =>
    [...automationKeys.all(slug), "list", scope.type, scope.uuid] as const,
  runs: (slug: string, uuid: string) =>
    [...automationKeys.all(slug), "runs", uuid] as const,
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

export function useAutomations(scope: WorkAutomationScope) {
  const slug = useSlug();
  return useQuery({
    queryKey: automationKeys.list(slug, scope),
    queryFn: () => automationsService.list(slug, scope),
    enabled: Boolean(slug && scope.uuid),
    retry: (count, error) =>
      count < 1 &&
      !(isApiError(error) && (error.isNotFound || error.isForbidden)),
  });
}

export function useAutomationRuns(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: automationKeys.runs(slug, uuid),
    queryFn: () => automationsService.runs(slug, uuid),
    enabled: Boolean(slug && uuid),
    // Rules run in the background.
    refetchOnMount: "always",
  });
}

/** A rule of a department is also in the lists of its projects. */
function useAutomationMutation<T>(
  run: (slug: string, input: T) => Promise<unknown>,
  { toast = true, success }: { toast?: boolean; success?: string } = {},
) {
  const { t } = useLocale();
  const slug = useSlug();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: T) => run(slug, input),
    onSuccess: success ? () => appToast.success(t(success)) : undefined,
    onError: toast
      ? (error: Error) => appToast.error(error.message)
      : undefined,
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: automationKeys.all(slug) }),
  });
}

/** Adds a rule to `scope`, or replaces `rule`. The dialog shows errors. */
export const useSaveAutomation = () =>
  useAutomationMutation(
    (
      slug,
      input: {
        scope: WorkAutomationScope;
        rule?: string;
        body: WorkAutomationInput;
      },
    ) =>
      input.rule
        ? automationsService.update(slug, input.rule, input.body)
        : automationsService.create(slug, input.scope, input.body),
    { toast: false },
  );

export const useToggleAutomation = () =>
  useAutomationMutation((slug, input: { rule: string; enabled: boolean }) =>
    automationsService.toggle(slug, input.rule, input.enabled),
  );

export const useDeleteAutomation = () =>
  useAutomationMutation(
    (slug, rule: string) => automationsService.remove(slug, rule),
    { success: "work.automations.deleted" },
  );
