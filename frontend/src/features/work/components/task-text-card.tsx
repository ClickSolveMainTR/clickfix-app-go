"use client";

import { Pencil } from "lucide-react";
import { useCallback, useMemo, useState } from "react";

import { EntitySectionCard } from "@/components/entity";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { TaskEditor } from "@/features/work/components/task-editor";
import { TaskMarkdown } from "@/features/work/components/task-markdown";
import {
  useAttachFiles,
  useSearchTasks,
  useTaskPeople,
  useUpdateTask,
} from "@/features/work/hooks/use-tasks";
import { useLiveDraft } from "@/features/work/hooks/use-live-draft";
import { isOutdated } from "@/features/work/lib/live-draft-state";
import { toMention } from "@/features/work/lib/task-text";
import type { WorkTaskDetail } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const MAX_LENGTH = 50_000;

/** Title and description; the pencil turns them into a form. */
export function TaskTextCard({ task }: { task: WorkTaskDetail }) {
  const { t } = useLocale();
  const [editing, setEditing] = useState(false);
  if (editing) {
    return <TaskTextForm task={task} onClose={() => setEditing(false)} />;
  }
  return (
    <EntitySectionCard
      title={t("work.tasks.fields.description")}
      actions={
        task.can_edit ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setEditing(true)}
          >
            <Pencil className="size-4" />
            {t("work.tasks.actions.edit")}
          </Button>
        ) : null
      }
    >
      {task.description.trim() ? (
        <TaskMarkdown
          task={task.uuid}
          markdown={task.description}
          mentions={task.mentions}
        />
      ) : (
        <p className="text-muted-foreground text-sm">
          {t("work.tasks.no_description")}
        </p>
      )}
    </EntitySectionCard>
  );
}

type Text = { title: string; description: string };
type Draft = Text & { mention_uuids: string[] };

/**
 * The description is a draft everybody who edits it shares (TMS-37), the title
 * is not. Where live editing is not available the draft is one's own.
 */
function TaskTextForm({
  task,
  onClose,
}: {
  task: WorkTaskDetail;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const update = useUpdateTask(task);
  // The text the person started from.
  const [base, setBase] = useState<Text>({
    title: task.title,
    description: task.description,
  });
  const [draft, setDraft] = useState<Draft>({
    ...base,
    mention_uuids: task.mentions.map((person) => person.uuid),
  });
  const [discards, setDiscards] = useState(0);
  const { draft: live, state, failed } = useLiveDraft(task.uuid);
  const searchPeople = useTaskPeople(task);
  const except = useMemo(() => [task.uuid], [task.uuid]);
  const searchTasks = useSearchTasks(task.project.uuid, except);
  const attach = useAttachFiles(task.uuid);
  const mentions = useMemo(() => task.mentions.map(toMention), [task.mentions]);
  const saved = useMemo(
    () => ({ text: task.description, version: task.version }),
    [task.description, task.version],
  );
  const set = useCallback(
    (part: Partial<Draft>) => setDraft((now) => ({ ...now, ...part })),
    [],
  );

  const tooLong = draft.description.length > MAX_LENGTH;
  const usable = live === null || Boolean(state?.ready);
  // In a live draft the saved text is the one everybody started from.
  const start = live ? (state?.base ?? "") : base.description;
  const textChanged = usable && draft.description !== start;
  const blocked = update.isPending || tooLong || !usable || !draft.title.trim();

  const save = () => {
    if (blocked) return;
    const title = draft.title.trim();
    const body: Partial<Draft> = {};
    if (title !== base.title) body.title = title;
    if (textChanged) {
      body.description = draft.description;
      body.mention_uuids = draft.mention_uuids;
    }
    if (!Object.keys(body).length) {
      onClose();
      return;
    }
    // The page may have loaded somebody else's text while this one was
    // written: say so once instead of replacing it silently.
    const titleClash = body.title !== undefined && task.title !== base.title;
    const textClash =
      textChanged &&
      task.description !== draft.description &&
      (live && state
        ? isOutdated(state, saved)
        : task.description !== base.description);
    if (titleClash || textClash) {
      setBase({ title: task.title, description: task.description });
      if (textClash) live?.settle(saved.text, saved.version, null);
      appToast.error(t("work.tasks.errors.text_changed"));
      return;
    }
    update.mutate(body, {
      onSuccess: (next) => {
        if (body.description !== undefined) {
          live?.settle(next.description, next.version, body.description);
        }
        onClose();
      },
    });
  };

  return (
    <EntitySectionCard title={t("work.tasks.edit_title")}>
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          save();
        }}
      >
        <div className="space-y-2">
          <Label htmlFor="task-title">{t("work.tasks.fields.title")}</Label>
          <Input
            id="task-title"
            value={draft.title}
            maxLength={300}
            autoFocus
            onChange={(event) => set({ title: event.target.value })}
          />
        </div>
        <div className="space-y-2">
          <Label>{t("work.tasks.fields.description")}</Label>
          {live === undefined ? (
            <Skeleton className="h-60 w-full" />
          ) : (
            <TaskEditor
              // From a live draft to one's own when the service is not there.
              key={live ? "live" : "own"}
              scope={task.uuid}
              projectKey={task.project.key}
              initial={base.description}
              mentions={mentions}
              label={t("work.tasks.fields.description")}
              className="min-h-48!"
              live={live ? { draft: live, saved, discards } : undefined}
              searchPeople={searchPeople}
              searchTasks={searchTasks}
              onAttach={attach}
              onChange={({ markdown, mention_uuids }) =>
                set({ description: markdown, mention_uuids })
              }
            />
          )}
          <div aria-live="polite" className="text-muted-foreground text-xs">
            {tooLong ? (
              <p role="alert" className="text-destructive text-sm">
                {t("work.tasks.validation.description_too_long")}
              </p>
            ) : (
              <p>{t("work.tasks.editor_hint")}</p>
            )}
            {failed ? <p>{t("work.tasks.live.alone")}</p> : null}
            {state?.denied ? (
              <p role="alert" className="text-destructive">
                {t("work.tasks.live.denied")}
              </p>
            ) : state && !state.ready ? (
              <p>{t("work.tasks.live.connecting")}</p>
            ) : state && !state.online ? (
              <p>{t("work.tasks.live.offline")}</p>
            ) : null}
            {state?.others.length ? (
              <p className="text-foreground">
                {t("work.tasks.live.others", {
                  names: state.others.join(", "),
                })}
              </p>
            ) : null}
            {live && textChanged ? (
              <p>
                {t("work.tasks.live.unsaved")}{" "}
                <Button
                  type="button"
                  size="sm"
                  variant="link"
                  className="h-auto p-0 text-xs"
                  disabled={!state?.online || update.isPending}
                  onClick={() => setDiscards((now) => now + 1)}
                >
                  {t("work.tasks.live.discard")}
                </Button>
              </p>
            ) : null}
          </div>
        </div>
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={update.isPending}
            onClick={onClose}
          >
            {live ? t("work.tasks.live.close") : t("form.cancel")}
          </Button>
          <Button type="submit" disabled={blocked}>
            {t("work.tasks.actions.save")}
          </Button>
        </div>
      </form>
    </EntitySectionCard>
  );
}
