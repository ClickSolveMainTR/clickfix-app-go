"use client";

import { Pencil } from "lucide-react";
import { useMemo, useState } from "react";

import { EntitySectionCard } from "@/components/entity";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { TaskEditor } from "@/features/work/components/task-editor";
import { TaskMarkdown } from "@/features/work/components/task-markdown";
import {
  useAttachFiles,
  useSearchTasks,
  useTaskPeople,
  useUpdateTask,
} from "@/features/work/hooks/use-tasks";
import { toMention } from "@/features/work/lib/task-text";
import type { WorkTaskDetail } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const MAX_LENGTH = 50_000;

type Text = { title: string; description: string };
type Draft = Text & { mention_uuids: string[] };

/** Title and description; the pencil turns them into a form. */
export function TaskTextCard({ task }: { task: WorkTaskDetail }) {
  const { t } = useLocale();
  const update = useUpdateTask(task);
  // `base` is the text the person started from.
  const [edit, setEdit] = useState<{ base: Text; draft: Draft } | null>(null);
  const searchPeople = useTaskPeople(task);
  const except = useMemo(() => [task.uuid], [task.uuid]);
  const searchTasks = useSearchTasks(task.project.uuid, except);
  const attach = useAttachFiles(task.uuid);
  const tooLong = (edit?.draft.description.length ?? 0) > MAX_LENGTH;

  const start = () => {
    const text = { title: task.title, description: task.description };
    const mention_uuids = task.mentions.map((person) => person.uuid);
    setEdit({ base: text, draft: { ...text, mention_uuids } });
  };
  const set = (part: Partial<Draft>) =>
    setEdit((now) => now && { ...now, draft: { ...now.draft, ...part } });
  const save = () => {
    if (!edit || tooLong) return;
    const { base, draft } = edit;
    const title = draft.title.trim();
    const body: Partial<Draft> = {};
    if (title !== base.title) body.title = title;
    if (draft.description !== base.description) {
      body.description = draft.description;
      body.mention_uuids = draft.mention_uuids;
    }
    if (!Object.keys(body).length) {
      setEdit(null);
      return;
    }
    // The page may have loaded somebody else's text while this one was
    // written: say so once instead of replacing it silently.
    if (
      (body.title !== undefined && task.title !== base.title) ||
      (body.description !== undefined && task.description !== base.description)
    ) {
      setEdit({
        base: { title: task.title, description: task.description },
        draft,
      });
      appToast.error(t("work.tasks.errors.text_changed"));
      return;
    }
    update.mutate(body, { onSuccess: () => setEdit(null) });
  };

  if (!edit) {
    return (
      <EntitySectionCard
        title={t("work.tasks.fields.description")}
        actions={
          task.can_edit ? (
            <Button type="button" size="sm" variant="outline" onClick={start}>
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
            value={edit.draft.title}
            maxLength={300}
            autoFocus
            onChange={(event) => set({ title: event.target.value })}
          />
        </div>
        <div className="space-y-2">
          <Label>{t("work.tasks.fields.description")}</Label>
          <TaskEditor
            scope={task.uuid}
            projectKey={task.project.key}
            initial={edit.base.description}
            mentions={task.mentions.map(toMention)}
            label={t("work.tasks.fields.description")}
            className="min-h-48!"
            searchPeople={searchPeople}
            searchTasks={searchTasks}
            onAttach={attach}
            onChange={({ markdown, mention_uuids }) =>
              set({ description: markdown, mention_uuids })
            }
          />
          {tooLong ? (
            <p role="alert" className="text-destructive text-sm">
              {t("work.tasks.validation.description_too_long")}
            </p>
          ) : (
            <p className="text-muted-foreground text-xs">
              {t("work.tasks.editor_hint")}
            </p>
          )}
        </div>
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={update.isPending}
            onClick={() => setEdit(null)}
          >
            {t("form.cancel")}
          </Button>
          <Button
            type="submit"
            disabled={update.isPending || tooLong || !edit.draft.title.trim()}
          >
            {t("work.tasks.actions.save")}
          </Button>
        </div>
      </form>
    </EntitySectionCard>
  );
}
