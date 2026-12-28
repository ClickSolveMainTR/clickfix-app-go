"use client";

import { useEffect, useState, useSyncExternalStore } from "react";

import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import type { LiveDraft } from "@/features/work/lib/live-draft";
import { pagesService } from "@/features/work/services/pages.service";
import { tasksService } from "@/features/work/services/tasks.service";
import { isApiError } from "@/lib/api/client";

/** How long to wait for the live text before the person writes alone. */
const PATIENCE = 8_000;

const SESSIONS = {
  task: tasksService.draftSession,
  page: pagesService.draftSession,
};

const never = () => () => {};
const nothing = () => null;

/**
 * Joins the live draft of a description or a wiki page. `draft` is undefined while that is not
 * decided yet, and null when the text is edited alone: live editing is not set
 * up or, with `failed`, cannot be reached.
 */
export function useLiveDraft(kind: keyof typeof SESSIONS, uuid: string) {
  const slug = useActiveOrganization().active?.slug ?? "";
  const [open, setOpen] = useState<{
    draft: LiveDraft | null;
    failed: boolean;
  } | null>(null);
  useEffect(() => {
    let gone = false;
    let draft: LiveDraft | null = null;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const alone = (failed: boolean) => {
      if (!gone) setOpen({ draft: null, failed });
      draft?.destroy();
    };
    void (async () => {
      try {
        const [session, live] = await Promise.all([
          SESSIONS[kind](slug, uuid),
          import("@/features/work/lib/live-draft"),
        ]);
        if (gone) return;
        if (!session.enabled) return alone(false);
        const joined = new live.LiveDraft(
          session,
          async () => (await SESSIONS[kind](slug, uuid)).token,
          (error) =>
            isApiError(error) && (error.isForbidden || error.isNotFound),
        );
        draft = joined;
        setOpen({ draft: joined, failed: false });
        timer = setTimeout(() => {
          const state = joined.snapshot();
          if (!state.ready && !state.denied) alone(true);
        }, PATIENCE);
      } catch {
        alone(true);
      }
    })();
    return () => {
      gone = true;
      clearTimeout(timer);
      draft?.destroy();
    };
  }, [kind, slug, uuid]);
  const draft = open?.draft;
  const state = useSyncExternalStore(
    draft?.subscribe ?? never,
    draft?.snapshot ?? nothing,
    nothing,
  );
  return { draft, state, failed: open?.failed ?? false };
}
