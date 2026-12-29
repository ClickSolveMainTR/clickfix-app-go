"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { mailboxErrorKey } from "@/features/work/lib/mailbox-errors";
import { mailboxesService } from "@/features/work/services/mailboxes.service";
import type { WorkMailboxInput } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const mailboxesKey = (slug: string) =>
  ["tenant", slug, "work", "mailboxes"] as const;

const useSlug = () => useActiveOrganization().active?.slug ?? "";

/** The addresses whose mail becomes requests of the project (TMS-48). */
export function useProjectMailboxes(project: string) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...mailboxesKey(slug), "project", project],
    queryFn: () => mailboxesService.list(slug, project),
    enabled: Boolean(slug),
  });
}

/** Where the mail of a channel goes. */
export function useMailbox(channel: string, enabled: boolean) {
  const slug = useSlug();
  return useQuery({
    queryKey: [...mailboxesKey(slug), "channel", channel],
    queryFn: () => mailboxesService.get(slug, channel),
    enabled: Boolean(slug) && enabled,
  });
}

export function useSetMailbox(channel: string) {
  const slug = useSlug();
  const { t } = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (body: WorkMailboxInput) =>
      mailboxesService.set(slug, channel, body),
    onError: (error) => {
      const key = isApiError(error) ? mailboxErrorKey(error.code) : null;
      appToast.error(t(key ?? "common.error_generic"));
    },
    // Also after an error: somebody else may have changed it.
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: mailboxesKey(slug) }),
  });
}
