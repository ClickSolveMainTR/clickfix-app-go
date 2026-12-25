"use client";

import { Pencil } from "lucide-react";
import { useState } from "react";

import { EntitySectionCard } from "@/components/entity";
import { MarkdownContent } from "@/components/markdown/markdown-content";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useUpdateTask } from "@/features/work/hooks/use-tasks";
import type { WorkTaskDetail } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

type Text = { title: string; description: string };

/** Title and description; the pencil turns them into a form. */
export function TaskTextCard({ task }: { task: WorkTaskDetail }) {
  const { t } = useLocale();
  const update = useUpdateTask(task);
  // `base` is the text the person started from.
  const [edit, setEdit] = useState<{ base: Text; draft: Text } | null>(null);

  const start = () => {
    const text = { title: task.title, description: task.description };
    setEdit({ base: text, draft: text });
  };
  const set = (part: Partial<Text>) =>
    setEdit((now) => now && { ...now, draft: { ...now.draft, ...part } });
  const save = () => {
    if (!edit) return;
    const { base, draft } = edit;
    const title = draft.title.trim();
    const body: Partial<Text> = {};
    if (title !== base.title) body.title = title;
    if (draft.description !== base.description) {
      body.description = draft.description;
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
          <MarkdownContent markdown={task.description} />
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
          <Label htmlFor="task-description">
            {t("work.tasks.fields.description")}
          </Label>
          <Textarea
            id="task-description"
            value={edit.draft.description}
            maxLength={50000}
            rows={10}
            onChange={(event) => set({ description: event.target.value })}
          />
          <p className="text-muted-foreground text-xs">
            {t("work.tasks.markdown_hint")}
          </p>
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
            disabled={update.isPending || !edit.draft.title.trim()}
          >
            {t("work.tasks.actions.save")}
          </Button>
        </div>
      </form>
    </EntitySectionCard>
  );
}
