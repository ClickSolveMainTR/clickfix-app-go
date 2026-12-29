"use client";

import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useEffect, useMemo, useRef } from "react";

import { permissions } from "@/config/permissions";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { channelsService } from "@/features/work/services/channels.service";
import type {
  WorkChannelMessage,
  WorkChannelOpenInput,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { usePermission } from "@/providers/permission-provider";

const MESSAGE_PAGE_SIZE = 50;

export const channelsKeys = {
  all: (slug: string) => ["tenant", slug, "work", "channels"] as const,
  list: (slug: string) => [...channelsKeys.all(slug), "list"] as const,
  available: (slug: string) =>
    [...channelsKeys.all(slug), "available"] as const,
  messages: (slug: string, uuid: string) =>
    [...channelsKeys.all(slug), "messages", uuid] as const,
};

function retry(failureCount: number, error: unknown) {
  if (isApiError(error) && (error.isNotFound || error.isForbidden)) {
    return false;
  }
  return failureCount < 1;
}

export function useWorkChannelsList() {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { can } = usePermission();

  return useQuery({
    queryKey: channelsKeys.list(slug),
    queryFn: () =>
      channelsService.list(slug, { limit: 100, offset: 0 }, { silent: true }),
    enabled: Boolean(slug) && can(permissions.tenant.work.access),
    retry,
  });
}

export function useAvailableWorkChannels(enabled = true) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { can } = usePermission();

  return useQuery({
    queryKey: channelsKeys.available(slug),
    queryFn: () => channelsService.available(slug, { silent: true }),
    enabled: enabled && Boolean(slug) && can(permissions.tenant.work.access),
    retry,
  });
}

export function useOpenWorkChannel() {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const qc = useQueryClient();

  return useMutation({
    mutationFn: (body: WorkChannelOpenInput) =>
      channelsService.open(slug, body, { silent: true }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: channelsKeys.list(slug) });
      void qc.invalidateQueries({ queryKey: channelsKeys.available(slug) });
    },
  });
}

/**
 * Loads newest-first pages from the API and returns messages ordered oldest
 * at top, newest at bottom.
 */
export function useWorkChannelMessages(uuid: string | null) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const { can } = usePermission();

  const query = useInfiniteQuery({
    queryKey: channelsKeys.messages(slug, uuid ?? ""),
    initialPageParam: 0,
    queryFn: ({ pageParam }) =>
      channelsService.messages(
        slug,
        uuid as string,
        { limit: MESSAGE_PAGE_SIZE, offset: pageParam },
        { silent: true },
      ),
    getNextPageParam: (lastPage, allPages) => {
      const loaded = allPages.reduce((sum, p) => sum + p.items.length, 0);
      return loaded < lastPage.total ? loaded : undefined;
    },
    enabled: Boolean(slug && uuid) && can(permissions.tenant.work.access),
    retry,
  });

  const items = useMemo<WorkChannelMessage[]>(() => {
    if (!query.data) return [];
    const seen = new Set<string>();
    const combined: WorkChannelMessage[] = [];
    for (const page of query.data.pages) {
      for (const m of page.items) {
        if (!seen.has(m.uuid)) {
          seen.add(m.uuid);
          combined.push(m);
        }
      }
    }
    return combined.reverse();
  }, [query.data]);

  return { ...query, items };
}

export function useSendWorkChannelMessage(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const qc = useQueryClient();

  return useMutation({
    // The message goes first and the file onto it. A failed upload does not
    // fail the send, or trying again would post the message twice.
    mutationFn: async (v: { body: string; file?: File | null }) => {
      const message = await channelsService.postMessage(slug, uuid, v.body, {
        silent: true,
      });
      let uploadError: unknown;
      if (v.file) {
        await channelsService
          .upload(slug, uuid, message.uuid, v.file, { silent: true })
          .catch((e: unknown) => (uploadError = e));
      }
      return { message, uploadError };
    },
    onSuccess: () => {
      void qc.invalidateQueries({
        queryKey: channelsKeys.messages(slug, uuid),
      });
      void qc.invalidateQueries({ queryKey: channelsKeys.list(slug) });
    },
  });
}

/** Replies of a message, oldest first. Under the messages key, so the
 * channel's live events refresh them. */
export function useWorkChannelReplies(uuid: string, messageUuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const query = useQuery({
    queryKey: [...channelsKeys.messages(slug, uuid), "replies", messageUuid],
    queryFn: () =>
      channelsService.replies(slug, uuid, messageUuid, { silent: true }),
    enabled: Boolean(slug),
    retry,
  });
  const items = useMemo(
    () => [...(query.data?.items ?? [])].reverse(),
    [query.data],
  );
  return { ...query, items };
}

export function useSendWorkChannelReply(uuid: string, messageUuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const qc = useQueryClient();

  return useMutation({
    mutationFn: (body: string) =>
      channelsService.postMessage(
        slug,
        uuid,
        body,
        { silent: true },
        messageUuid,
      ),
    onSuccess: () => {
      void qc.invalidateQueries({
        queryKey: channelsKeys.messages(slug, uuid),
      });
      void qc.invalidateQueries({ queryKey: channelsKeys.list(slug) });
    },
  });
}

export function useEditWorkChannelMessage(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const qc = useQueryClient();

  return useMutation({
    mutationFn: (v: { messageUuid: string; body: string }) =>
      channelsService.editMessage(
        slug,
        uuid,
        v.messageUuid,
        { body: v.body },
        { silent: true },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({
        queryKey: channelsKeys.messages(slug, uuid),
      });
      void qc.invalidateQueries({ queryKey: channelsKeys.list(slug) });
    },
  });
}

export function useDeleteWorkChannelMessage(uuid: string) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const qc = useQueryClient();

  return useMutation({
    mutationFn: (messageUuid: string) =>
      channelsService.deleteMessage(slug, uuid, messageUuid, { silent: true }),
    onSuccess: () => {
      void qc.invalidateQueries({
        queryKey: channelsKeys.messages(slug, uuid),
      });
      void qc.invalidateQueries({ queryKey: channelsKeys.list(slug) });
    },
  });
}

export function useMarkWorkChannelRead(
  uuid: string,
  newestMessageUuid: string | undefined,
) {
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const qc = useQueryClient();
  const lastMarkedRef = useRef<string | null>(null);

  const mutate = useMutation({
    mutationFn: () => channelsService.markRead(slug, uuid, { silent: true }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: channelsKeys.list(slug) });
    },
  });

  useEffect(() => {
    if (!slug || !uuid) return;
    const marker = `${uuid}:${newestMessageUuid ?? "empty"}`;
    if (lastMarkedRef.current === marker) return;
    lastMarkedRef.current = marker;
    mutate.mutate();
  }, [slug, uuid, newestMessageUuid, mutate]);
}
