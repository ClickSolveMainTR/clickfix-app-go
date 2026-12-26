"use client";

import { useQuery } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  accessKeys,
  retry,
  useAccessMutation,
} from "@/features/work/hooks/use-access";
import { accessReviewsService } from "@/features/work/services/access-reviews.service";
import { accessService } from "@/features/work/services/access.service";
import { projectsService } from "@/features/work/services/projects.service";
import type { WorkAccessGrant, WorkAccessReview } from "@/features/work/types";

type Page = { limit: number; offset: number };

/** Every query of a review starts with this, so paging never shows the rows of another one. */
function useReviewQuery<T>(
  scope: string[],
  params: object,
  queryFn: (slug: string) => Promise<T>,
) {
  const slug = useActiveOrganization().active?.slug ?? "";
  const prefix = [...accessKeys.all(slug), "reviews", ...scope];
  return useQuery({
    queryKey: [...prefix, params],
    queryFn: () => queryFn(slug),
    enabled: Boolean(slug),
    placeholderData: (previous, query) =>
      prefix.every((part, index) => query?.queryKey[index] === part)
        ? previous
        : undefined,
    retry,
  });
}

export const useAccessReviewSettings = () =>
  useReviewQuery(["settings"], {}, accessReviewsService.settings);

export const useAccessReviews = (
  params: Page & { status?: WorkAccessReview["status"] },
) =>
  useReviewQuery(["list"], params, (slug) =>
    accessReviewsService.list(slug, params),
  );

export const useAccessReview = (uuid: string) =>
  useReviewQuery(["one", uuid], {}, (slug) =>
    accessReviewsService.get(slug, uuid),
  );

export const useAccessReviewPeople = (uuid: string, params: Page) =>
  useReviewQuery(["people", uuid], params, (slug) =>
    accessReviewsService.people(slug, uuid, params),
  );

export const useAccessReviewProjects = (
  uuid: string,
  user: string,
  params: Page & { q?: string },
) =>
  useReviewQuery(["projects", uuid, user], params, (slug) =>
    accessReviewsService.access(slug, uuid, user, params),
  );

export const useAccessReviewGrants = (uuid: string, user: string) =>
  useReviewQuery(["grants", uuid, user], {}, (slug) =>
    accessReviewsService.grants(slug, uuid, user),
  );

export function useSaveAccessReviewSettings() {
  return useAccessMutation(
    (slug, enabled: boolean) =>
      accessReviewsService.saveSettings(slug, enabled),
    "work.reviews.toast.settings_saved",
  );
}

export function useReviewPerson(uuid: string) {
  return useAccessMutation(
    (slug, user: string) => accessReviewsService.review(slug, uuid, user),
    "work.reviews.toast.reviewed",
  );
}

/** Takes a role away with the endpoint it belongs to: a project has members, the rest has roles. */
export function useRevokeGrant(user: string) {
  return useAccessMutation((slug, grant: WorkAccessGrant) => {
    const { type, uuid } = grant.scope;
    if (type === "project") {
      return projectsService.removeMember(slug, uuid, user);
    }
    if (type === "user") throw new Error("a role is never on a person");
    return accessService.revoke(slug, {
      scope: { type, uuid },
      role: grant.custom_role?.uuid ?? grant.role,
      subject: { type: "user", uuid: user },
    });
  }, "work.access.toast.revoked");
}
