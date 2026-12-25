"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { permissions } from "@/config/permissions";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { privacyService } from "@/features/work/services/privacy.service";
import type {
  WorkPrivacyAudience,
  WorkPrivacyNoticeInput,
  WorkRetentionPeriods,
  WorkSubjectRequestInput,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { download } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";
import { appToast } from "@/providers/toast-provider";

/** Versions shown; older ones stay in the API. */
const VERSIONS = 100;

/** Query keys carry the organization slug. */
const privacyKeys = {
  all: (slug: string) => ["tenant", slug, "work", "privacy"] as const,
  own: (slug: string) => [...privacyKeys.all(slug), "own"] as const,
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

/** The notice the caller is shown. */
export function useOwnPrivacyNotice() {
  const slug = useSlug();
  const { can } = usePermission();
  return useQuery({
    queryKey: privacyKeys.own(slug),
    queryFn: () => privacyService.own(slug),
    enabled: Boolean(slug) && can(permissions.tenant.work.access),
    staleTime: 60_000,
    retry,
  });
}

export function useReadPrivacyNotice() {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (uuid: string) => privacyService.read(slug, uuid),
    onSuccess: (data) => {
      queryClient.setQueryData(privacyKeys.own(slug), data);
      void queryClient.invalidateQueries({ queryKey: privacyKeys.all(slug) });
    },
    onError: (error) => {
      // A newer version came out while this one was open: show that one.
      if (isApiError(error) && error.status === 409) {
        appToast.info(t("work.privacy.superseded"));
        void queryClient.invalidateQueries({ queryKey: privacyKeys.own(slug) });
        return;
      }
      appToast.error(t("work.privacy.read_failed"));
    },
  });
}

export function usePrivacyNotices(audience: WorkPrivacyAudience) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...privacyKeys.all(slug), "notices", audience],
    queryFn: () => privacyService.list(slug, { audience, limit: VERSIONS }),
    enabled: Boolean(slug),
    retry,
  });
}

export function usePublishPrivacyNotice() {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkPrivacyNoticeInput) =>
      privacyService.publish(slug, body),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: privacyKeys.all(slug) });
      appToast.success(t("work.privacy.published"));
    },
  });
}

export function usePrivacyPeople(
  uuid: string,
  params: { status: "read" | "unread"; limit: number; offset: number },
) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...privacyKeys.all(slug), "people", uuid, params],
    queryFn: () => privacyService.people(slug, uuid, params),
    enabled: Boolean(slug && uuid),
    retry,
  });
}

export function useRetention() {
  const slug = useSlug();
  return useQuery({
    queryKey: [...privacyKeys.all(slug), "retention"],
    queryFn: () => privacyService.retention(slug),
    enabled: Boolean(slug),
    retry,
  });
}

export function useSaveRetention() {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkRetentionPeriods) =>
      privacyService.saveRetention(slug, body),
    onSuccess: (data) => {
      queryClient.setQueryData([...privacyKeys.all(slug), "retention"], data);
      appToast.success(t("work.privacy.retention.saved"));
    },
  });
}

export function useDestructionReports(params: {
  limit: number;
  offset: number;
}) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...privacyKeys.all(slug), "reports", params],
    queryFn: () => privacyService.destructionReports(slug, params),
    enabled: Boolean(slug),
    retry,
  });
}

export function usePrivacyInventory() {
  const slug = useSlug();
  return useQuery({
    queryKey: [...privacyKeys.all(slug), "inventory"],
    queryFn: () => privacyService.inventory(slug),
    enabled: Boolean(slug),
    staleTime: Infinity,
    retry,
  });
}

/** Finds the people a request can be about (TMS-84). */
export function useSearchPrivacySubjects() {
  const slug = useSlug();
  return async (q: string) => (await privacyService.subjects(slug, q)).items;
}

export function useSubjectRequests(params: { limit: number; offset: number }) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...privacyKeys.all(slug), "requests", params],
    queryFn: () => privacyService.requests(slug, params),
    placeholderData: (previous) => previous,
    enabled: Boolean(slug),
    // The worker carries requests out: poll while one is open.
    refetchInterval: (query) =>
      query.state.data?.items.some(
        (r) => r.status === "pending" || r.status === "processing",
      )
        ? 5_000
        : false,
    retry,
  });
}

export function useCreateSubjectRequest() {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkSubjectRequestInput) =>
      privacyService.createRequest(slug, body),
    onSuccess: (_, body) => {
      appToast.success(
        t(
          body.kind === "erase"
            ? "privacy.toast.erase_queued"
            : "privacy.toast.export_queued",
        ),
      );
      void queryClient.invalidateQueries({
        queryKey: [...privacyKeys.all(slug), "requests"],
      });
    },
  });
}

export function useDownloadSubjectRequest() {
  const slug = useSlug();
  const { t } = useLocale();
  return useMutation({
    mutationFn: (uuid: string) => privacyService.downloadRequest(slug, uuid),
    onSuccess: (blob) => download(blob, "data-subject.zip"),
    onError: () => appToast.error(t("privacy.download_failed")),
  });
}
