"use client";

import { useEffect, useMemo, useState } from "react";

import { EntitySectionCard } from "@/components/entity";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { LiveDraftStatus } from "@/features/work/components/live-draft-status";
import { TaskEditor } from "@/features/work/components/task-editor";
import { useLiveDraft } from "@/features/work/hooks/use-live-draft";
import {
  isPageChanged,
  usePageMutation,
  useReloadPage,
} from "@/features/work/hooks/use-pages";
import { useSearchTasks } from "@/features/work/hooks/use-tasks";
import { clashes, type PageText } from "@/features/work/lib/page-tree";
import { pagesService } from "@/features/work/services/pages.service";
import type { WorkPage, WorkPagePatch } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const MAX_LENGTH = 100_000;
const NOTHING: string[] = [];

/**
 * Title and text of a page (TMS-38). As with a task, the text of a wiki page
 * is a draft everybody who edits it shares; a note is written alone.
 */
export function WikiPageForm({
  page,
  onUnsaved,
  onClose,
}: {
  page: WorkPage;
  /** Whether leaving now would lose something. */
  onUnsaved: (unsaved: boolean) => void;
  onClose: () => void;
}) {
  const { t } = useLocale();
  // What the person started from.
  const [base, setBase] = useState({
    title: page.title,
    body: page.body,
    version: page.version,
  });
  const [draft, setDraft] = useState<PageText>({
    title: page.title,
    body: page.body,
  });
  const [discards, setDiscards] = useState(0);
  const { draft: live, state, failed } = useLiveDraft("page", page.uuid);
  const reload = useReloadPage(page.uuid);
  const save = usePageMutation(
    (slug, body: WorkPagePatch) => pagesService.update(slug, page.uuid, body),
    { quiet: isPageChanged },
  );
  const searchTasks = useSearchTasks(page.project?.uuid ?? "", NOTHING);
  const saved = useMemo(
    () => ({ text: page.body, version: page.version }),
    [page.body, page.version],
  );

  const title = draft.title.trim();
  const usable = live === null || Boolean(state?.ready);
  // In a live draft the saved text is the one everybody started from.
  const start = live
    ? { title: base.title, body: state?.base ?? "" }
    : { title: base.title, body: base.body };
  const titleChanged = title !== start.title;
  const bodyChanged = usable && draft.body !== start.body;
  const tooLong = [...draft.body].length > MAX_LENGTH;
  const blocked = save.isPending || tooLong || !usable || !title;

  // A shared draft stays when the page is closed.
  const unsaved = titleChanged || (!live && bodyChanged);
  useEffect(() => {
    onUnsaved(unsaved);
    return () => onUnsaved(false);
  }, [onUnsaved, unsaved]);

  const submit = async () => {
    if (blocked) return;
    const change: Partial<PageText> = {};
    if (titleChanged) change.title = title;
    if (bodyChanged) change.body = draft.body;
    if (!titleChanged && !bodyChanged) {
      onClose();
      return;
    }
    const finish = (next: WorkPage) => {
      if (change.body !== undefined) {
        live?.settle(next.body, next.version, change.body);
      }
      onClose();
    };
    // The others may have saved the shared text since this page was read, but
    // the title is still the one it was read with.
    const seen =
      live && state && !titleChanged
        ? Math.max(state.version, base.version)
        : base.version;
    try {
      finish(await save.mutateAsync({ ...change, version: seen }));
      return;
    } catch (error) {
      if (!isPageChanged(error)) return;
    }
    try {
      const now = await reload();
      if (!clashes(change, start, now)) {
        finish(await save.mutateAsync({ ...change, version: now.version }));
        return;
      }
      setBase({ title: now.title, body: now.body, version: now.version });
      if (change.title === undefined) set({ title: now.title });
      if (now.body !== start.body) live?.settle(now.body, now.version, null);
      appToast.error(t("work.tasks.errors.text_changed"));
    } catch (error) {
      appToast.error(
        error instanceof Error ? error.message : t("common.error_generic"),
      );
    }
  };
  const set = (part: Partial<PageText>) =>
    setDraft((now) => ({ ...now, ...part }));

  return (
    <EntitySectionCard title={t("work.wiki.edit_title")}>
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        <div className="space-y-2">
          <Label htmlFor="page-title">{t("work.wiki.fields.title")}</Label>
          <Input
            id="page-title"
            value={draft.title}
            maxLength={200}
            onChange={(event) => set({ title: event.target.value })}
          />
        </div>
        <div className="space-y-2">
          <Label>{t("work.wiki.fields.body")}</Label>
          {live === undefined ? (
            <Skeleton className="h-80 w-full" />
          ) : (
            <TaskEditor
              // From a live draft to one's own when the service is not there.
              key={live ? "live" : "own"}
              scope={page.uuid}
              projectKey={page.project?.key}
              initial={base.body}
              label={t("work.wiki.fields.body")}
              className="min-h-72!"
              live={live ? { draft: live, saved, discards } : undefined}
              searchTasks={page.project ? searchTasks : undefined}
              onChange={({ markdown }) => set({ body: markdown })}
            />
          )}
          <div aria-live="polite" className="text-muted-foreground text-xs">
            {tooLong ? (
              <p role="alert" className="text-destructive text-sm">
                {t("work.wiki.validation.body_too_long")}
              </p>
            ) : page.project ? (
              <p>{t("work.wiki.editor_hint")}</p>
            ) : null}
            <LiveDraftStatus
              state={state}
              failed={failed}
              unsaved={Boolean(live) && bodyChanged}
              pending={save.isPending}
              onDiscard={() => setDiscards((now) => now + 1)}
            />
          </div>
        </div>
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={save.isPending}
            onClick={onClose}
          >
            {live ? t("work.tasks.live.close") : t("form.cancel")}
          </Button>
          <Button type="submit" disabled={blocked}>
            {t("work.wiki.actions.save")}
          </Button>
        </div>
      </form>
    </EntitySectionCard>
  );
}
