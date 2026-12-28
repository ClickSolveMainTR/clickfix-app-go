"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback } from "react";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { useTaskPages } from "@/features/work/hooks/use-tasks";
import {
  type PageSpace,
  pagesService,
} from "@/features/work/services/pages.service";
import type { WorkPage } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { appToast } from "@/providers/toast-provider";

const pageKeys = {
  all: (slug: string) => ["tenant", slug, "work", "pages"] as const,
  detail: (slug: string, uuid: string) =>
    [...pageKeys.all(slug), "detail", uuid] as const,
};

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

/** Asking again does not help when access is denied. */
function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && (error.isNotFound || error.isForbidden)) {
    return false;
  }
  return failureCount < 1;
}

/** Departments whose wiki the person reads. */
export function usePageDepartments() {
  const slug = useSlug();
  return useQuery({
    queryKey: [...pageKeys.all(slug), "departments"],
    queryFn: () => pagesService.departments(slug),
    enabled: Boolean(slug),
    retry,
  });
}

/** The tree of a space or, with `deleted`, its trash. */
export function usePages(space: PageSpace, deleted = false) {
  const slug = useSlug();
  return useQuery({
    queryKey: [
      ...pageKeys.all(slug),
      deleted ? "trash" : "list",
      space.scope,
      space.uuid,
    ],
    queryFn: () => pagesService.list(slug, space, deleted),
    enabled: Boolean(slug),
    refetchOnMount: "always",
    retry,
  });
}

export function usePage(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: pageKeys.detail(slug, uuid),
    queryFn: () => pagesService.get(slug, uuid),
    enabled: Boolean(slug && uuid),
    refetchOnMount: "always",
    retry,
  });
}

/** Reads a page again, past the cache. */
export function useReloadPage(uuid: string) {
  const slug = useSlug();
  const queryClient = useQueryClient();
  return useCallback(
    () =>
      queryClient.fetchQuery({
        queryKey: pageKeys.detail(slug, uuid),
        queryFn: () => pagesService.get(slug, uuid),
        staleTime: 0,
      }),
    [queryClient, slug, uuid],
  );
}

export const usePageVersions = (page: string) =>
  useTaskPages(
    (slug) => [...pageKeys.all(slug), "versions", page],
    (slug, range) => pagesService.versions(slug, page, range),
  );

export function usePageVersion(page: string, version: number) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...pageKeys.all(slug), "version", page, version],
    queryFn: () => pagesService.version(slug, page, version),
    enabled: Boolean(slug),
    retry,
  });
}

export const isPageChanged = (error: unknown) =>
  isApiError(error) && error.code === "WORK_PAGE_CHANGED";

/**
 * A change of a page. Afterwards everything about pages is read again. `quiet`
 * errors are left to the caller.
 */
export function usePageMutation<T, R>(
  run: (slug: string, input: T) => Promise<R>,
  { quiet }: { quiet?: (error: unknown) => boolean } = {},
) {
  const slug = useSlug();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (input: T) => run(slug, input),
    onSuccess: (result) => {
      const page = result as Partial<WorkPage>;
      if (page.uuid && page.body !== undefined) {
        queryClient.setQueryData(pageKeys.detail(slug, page.uuid), result);
      }
    },
    onError: (error: Error) => {
      if (!quiet?.(error)) appToast.error(error.message);
    },
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: pageKeys.all(slug) }),
  });
}
