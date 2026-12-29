"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { unmatchedItems } from "@/features/work/lib/replacements";
import { configService } from "@/features/work/services/config.service";
import type {
  WorkConfigKind,
  WorkConfigReplacement,
  WorkConfigScope,
  WorkConfigSetInput,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Query keys carry the organization slug. */
export const configKeys = {
  all: (slug: string) => ["tenant", slug, "work", "config"] as const,
  scope: (slug: string, scope: WorkConfigScope) =>
    [...configKeys.all(slug), scope.type, scope.uuid] as const,
};

export function useWorkConfig(scope: WorkConfigScope) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  return useQuery({
    queryKey: configKeys.scope(slug, scope),
    queryFn: () => configService.get(slug, scope),
    enabled: Boolean(slug && scope.uuid),
    retry: (count, error) =>
      count < 1 &&
      !(isApiError(error) && (error.isNotFound || error.isForbidden)),
  });
}

/**
 * Saves a set, or without `body` lets the scope inherit it again. The caller
 * asks the user when tasks need a replacement (`unmatchedItems`).
 */
export function useSaveWorkConfig(
  scope: WorkConfigScope,
  kind: WorkConfigKind,
) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      body,
      replacements = [],
    }: {
      body: Omit<WorkConfigSetInput, "replacements"> | null;
      replacements?: WorkConfigReplacement[];
    }) =>
      body
        ? configService.save(slug, scope, kind, { ...body, replacements })
        : configService.reset(slug, scope, kind, replacements),
    onSuccess: () => appToast.success(t("work.config.saved")),
    onError: (error) => {
      if (unmatchedItems(error)) return;
      appToast.error(
        isApiError(error) && error.code === "WORK_CONFIG_CHANGED"
          ? t("work.config.changed_meanwhile")
          : error instanceof Error
            ? error.message
            : t("common.error_generic"),
      );
    },
    // Every scope below may inherit the set. After a conflict this loads the
    // version of the other person.
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: configKeys.all(slug) }),
  });
}
