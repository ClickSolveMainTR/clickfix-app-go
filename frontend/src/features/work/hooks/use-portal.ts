"use client";

import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { createContext, useCallback, useContext } from "react";

import {
  PORTAL_MESSAGE_PAGE,
  portalService,
  type PortalMessage,
} from "@/features/work/services/portal.service";
import type { WorkPortalMe, WorkPortalRequest } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";

/** Looks for answers while the page is open, and at once on coming back to it. */
const live = (seconds: number) =>
  ({
    refetchInterval: seconds * 1000,
    refetchOnWindowFocus: "always",
  }) as const;

/** Keys carry the organization; `data` is what one customer may see. */
const portalKeys = {
  me: (organization: string) => ["portal", organization, "me"] as const,
  data: (organization: string, ...rest: string[]) =>
    ["portal", organization, "data", ...rest] as const,
};

/** The signed-in customer, below PortalFrame. */
export const PortalContext = createContext<{
  organization: string;
  me: WorkPortalMe;
} | null>(null);

export function usePortal() {
  const value = useContext(PortalContext);
  if (!value) throw new Error("usePortal needs PortalFrame");
  return value;
}

/** Whoever is signed in; a 401 means nobody. */
export function usePortalMe(organization: string) {
  return useQuery({
    queryKey: portalKeys.me(organization),
    queryFn: () => portalService.me(organization),
    staleTime: 5 * 60_000,
  });
}

export function usePortalSignIn(organization: string) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({ email, code }: { email: string; code: string }) =>
      portalService.verify(organization, email, code),
    onSuccess: ({ account }) => {
      // Nothing of whoever was signed in before.
      queryClient.removeQueries({ queryKey: portalKeys.data(organization) });
      queryClient.setQueryData(portalKeys.me(organization), account);
    },
  });
}

export function usePortalSignOut() {
  const { organization } = usePortal();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => portalService.logout(organization),
    onSuccess: () =>
      queryClient.resetQueries({ queryKey: portalKeys.me(organization) }),
  });
}

/** Once the session has ended, the frame asks to sign in again. */
function useSessionGuard() {
  const { organization } = usePortal();
  const queryClient = useQueryClient();
  return useCallback(
    async <T>(call: Promise<T>): Promise<T> => {
      try {
        return await call;
      } catch (error) {
        if (isApiError(error) && error.isUnauthorized) {
          void queryClient.invalidateQueries({
            queryKey: portalKeys.me(organization),
          });
        }
        throw error;
      }
    },
    [organization, queryClient],
  );
}

export function usePortalNotice() {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  return useQuery({
    queryKey: portalKeys.data(organization, "notice"),
    queryFn: () => guard(portalService.notice(organization)),
    staleTime: 5 * 60_000,
  });
}

export function useReadPortalNotice() {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  const queryClient = useQueryClient();
  const queryKey = portalKeys.data(organization, "notice");
  return useMutation({
    mutationFn: (uuid: string) =>
      guard(portalService.readNotice(organization, uuid)),
    onSuccess: (notice) => queryClient.setQueryData(queryKey, notice),
    // Superseded meanwhile: the new version is shown instead.
    onError: () => queryClient.invalidateQueries({ queryKey }),
  });
}

export function usePortalProjects() {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  return useQuery({
    queryKey: portalKeys.data(organization, "projects"),
    queryFn: async () =>
      (await guard(portalService.projects(organization))).items,
  });
}

export function usePortalCategories(project: string) {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  return useQuery({
    queryKey: portalKeys.data(organization, "categories", project),
    queryFn: async () =>
      (await guard(portalService.categories(organization, project))).items,
    enabled: Boolean(project),
  });
}

export function usePortalRequests(project: string) {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  return useInfiniteQuery({
    queryKey: portalKeys.data(organization, "requests", project),
    queryFn: ({ pageParam }) =>
      guard(portalService.requests(organization, project, pageParam)),
    initialPageParam: 0,
    getNextPageParam: ({ offset, limit, total }) =>
      offset + limit < total ? offset + limit : undefined,
    enabled: Boolean(project),
    ...live(60),
  });
}

export function usePortalRequest(uuid: string) {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  return useQuery({
    queryKey: portalKeys.data(organization, "request", uuid),
    queryFn: () => guard(portalService.request(organization, uuid)),
    ...live(15),
  });
}

export function usePortalMessages(uuid: string) {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  return useInfiniteQuery({
    queryKey: portalKeys.data(organization, "messages", uuid),
    queryFn: ({ pageParam }) =>
      guard(portalService.messages(organization, uuid, pageParam)),
    initialPageParam: 0,
    getNextPageParam: ({ has_more }, pages) =>
      has_more ? pages.length * PORTAL_MESSAGE_PAGE : undefined,
    ...live(15),
  });
}

/** Shows the request as the API answered it and loads its lists again. */
function useStoreRequest() {
  const { organization } = usePortal();
  const queryClient = useQueryClient();
  return (request: WorkPortalRequest) => {
    queryClient.setQueryData(
      portalKeys.data(organization, "request", request.uuid),
      request,
    );
    void queryClient.invalidateQueries({
      queryKey: portalKeys.data(organization, "requests"),
    });
    return queryClient.invalidateQueries({
      queryKey: portalKeys.data(organization, "messages", request.uuid),
    });
  };
}

export function useCreatePortalRequest(project: string) {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  const store = useStoreRequest();
  return useMutation({
    mutationFn: (
      input: PortalMessage & { subject: string; category_uuid?: string },
    ) => guard(portalService.create(organization, project, input)),
    onSuccess: store,
  });
}

export function usePortalReply(uuid: string) {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  const store = useStoreRequest();
  return useMutation({
    mutationFn: (message: PortalMessage) =>
      guard(portalService.reply(organization, uuid, message)),
    onSuccess: store,
  });
}

export function useOpenPortalFile(uuid: string) {
  const { organization } = usePortal();
  const guard = useSessionGuard();
  return useMutation({
    mutationFn: (file: string) =>
      guard(portalService.openFile(organization, uuid, file)),
  });
}
