"use client";

import { useMemo, useState } from "react";

import { Button } from "@/components/ui/button";
import { TaskEditor } from "@/features/work/components/task-editor";
import {
  useAttachFiles,
  useSearchTasks,
  useTaskPeople,
} from "@/features/work/hooks/use-tasks";
import { toMention } from "@/features/work/lib/task-text";
import type {
  WorkComment,
  WorkCommentInput,
  WorkTaskDetail,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const MAX_LENGTH = 10_000;

/** Writes a comment, or changes `comment`. `@` offers people, `#` tasks. */
export function TaskCommentForm({
  task,
  comment,
  isPending,
  onSubmit,
  onCancel,
}: {
  task: WorkTaskDetail;
  comment?: WorkComment;
  isPending: boolean;
  /** `done` empties the form. */
  onSubmit: (body: WorkCommentInput, done: () => void) => void;
  onCancel?: () => void;
}) {
  const { t } = useLocale();
  const searchPeople = useTaskPeople(task);
  const except = useMemo(() => [task.uuid], [task.uuid]);
  const searchTasks = useSearchTasks(task.project.uuid, except);
  const attach = useAttachFiles(task.uuid);
  const mentions = comment?.mentions.map(toMention);
  const [round, setRound] = useState(0);
  const [text, setText] = useState({
    markdown: comment?.body ?? "",
    mention_uuids: mentions?.map((person) => person.uuid) ?? [],
  });
  const body = text.markdown.trim();
  const tooLong = body.length > MAX_LENGTH;
  const hint = t(
    // A dispatched department gets no list of tasks.
    task.via_dispatch
      ? "work.tasks.comment_placeholder_people"
      : "work.tasks.comment_placeholder",
  );

  const submit = () => {
    if (!body || tooLong || isPending) return;
    onSubmit({ body, mention_uuids: text.mention_uuids }, () => {
      setText({ markdown: "", mention_uuids: [] });
      setRound((now) => now + 1);
    });
  };

  return (
    <form
      className="space-y-2"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <TaskEditor
        key={round}
        scope={task.uuid}
        projectKey={task.project.key}
        initial={round ? "" : comment?.body}
        mentions={mentions}
        label={hint}
        placeholder={hint}
        autoFocus={Boolean(comment)}
        className="min-h-20!"
        searchPeople={searchPeople}
        searchTasks={task.via_dispatch ? undefined : searchTasks}
        onAttach={task.can_edit ? attach : undefined}
        onChange={setText}
        onSubmit={submit}
      />
      {tooLong ? (
        <p role="alert" className="text-destructive text-sm">
          {t("work.tasks.validation.comment_too_long")}
        </p>
      ) : null}
      <div className="flex justify-end gap-2">
        {onCancel ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={isPending}
            onClick={onCancel}
          >
            {t("form.cancel")}
          </Button>
        ) : null}
        <Button
          type="submit"
          size="sm"
          disabled={isPending || !body || tooLong}
        >
          {t(
            comment ? "work.tasks.actions.save" : "work.tasks.actions.comment",
          )}
        </Button>
      </div>
    </form>
  );
}
