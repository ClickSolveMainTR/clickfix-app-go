"use client";

import { useQuery } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  accessKeys,
  retry,
  useAccessMutation,
} from "@/features/work/hooks/use-access";
import {
  type ChatReviewBox,
  chatReviewsService,
} from "@/features/work/services/chat-reviews.service";
import type {
  WorkChatReview,
  WorkChatReviewInput,
  WorkChatReviewRejection,
} from "@/features/work/types";

type Page = { limit: number; offset: number };

function useSlug() {
  return useActiveOrganization().active?.slug ?? "";
}

export function useChatReviews(
  params: Page & { box: ChatReviewBox; status?: WorkChatReview["status"] },
  enabled: boolean,
) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...accessKeys.all(slug), "chat-reviews", params],
    queryFn: () => chatReviewsService.list(slug, params),
    enabled: Boolean(slug) && enabled,
    // Keep the rows while paging, but never those of another organization.
    placeholderData: (previous, query) =>
      query?.queryKey[1] === slug ? previous : undefined,
    // Others ask, decide and end reviews at any time.
    refetchInterval: 60_000,
    retry,
  });
}

export function useChatReview(uuid: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...accessKeys.all(slug), "chat-review", uuid],
    queryFn: () => chatReviewsService.get(slug, uuid),
    enabled: Boolean(slug),
    refetchInterval: 60_000,
    retry,
  });
}

/**
 * Messages of an open review. Each request is a read on record, so nothing
 * but opening a page may send one: no refetch, no retry, and a key outside the
 * module, whose queries reload after every change. The text is not kept after
 * the page is left.
 */
export function useChatReviewMessages(
  uuid: string,
  params: Page,
  enabled: boolean,
) {
  const slug = useSlug();
  return useQuery({
    queryKey: ["work-chat-review-messages", slug, uuid, params],
    queryFn: () => chatReviewsService.messages(slug, uuid, params),
    enabled: Boolean(slug) && enabled,
    staleTime: Infinity,
    gcTime: 0,
    refetchOnMount: false,
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** Errors are left to the form. */
export function useCreateChatReview() {
  return useAccessMutation(
    (slug, body: WorkChatReviewInput) => chatReviewsService.create(slug, body),
    "work.approvals.toast.sent",
  );
}

export function useApproveChatReview() {
  return useAccessMutation(
    (slug, uuid: string) => chatReviewsService.approve(slug, uuid),
    "work.chat_reviews.toast.approved",
  );
}

/** Errors are left to the form. */
export function useRejectChatReview() {
  return useAccessMutation(
    (slug, { uuid, body }: { uuid: string; body: WorkChatReviewRejection }) =>
      chatReviewsService.reject(slug, uuid, body),
    "work.approvals.toast.rejected",
  );
}

export function useCancelChatReview() {
  return useAccessMutation(
    (slug, uuid: string) => chatReviewsService.cancel(slug, uuid),
    "work.approvals.toast.cancelled",
  );
}

export function useRevokeChatReview() {
  return useAccessMutation(
    (slug, uuid: string) => chatReviewsService.revoke(slug, uuid),
    "work.chat_reviews.toast.revoked",
  );
}
