"use client";

import { Pencil, Trash2 } from "lucide-react";
import { useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Loading } from "@/components/common/loading";
import { TaskCommentForm } from "@/features/work/components/task-comment-form";
import { TaskMarkdown } from "@/features/work/components/task-markdown";
import { PagedList } from "@/features/work/components/task-parts";
import {
  useCommentEdits,
  useTaskComments,
  useTaskMutation,
} from "@/features/work/hooks/use-tasks";
import { tasksService } from "@/features/work/services/tasks.service";
import type {
  WorkComment,
  WorkCommentInput,
  WorkTaskDetail,
} from "@/features/work/types";
import { datetime, relativeDatetime } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

function EditsDialog({
  task,
  comment,
  onClose,
}: {
  task: string;
  comment: WorkComment;
  onClose: () => void;
}) {
  const { t, locale } = useLocale();
  const edits = useCommentEdits(task, comment.uuid);
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[80vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t("work.tasks.edits_title")}</DialogTitle>
          <DialogDescription>
            {t("work.tasks.edits_description")}
          </DialogDescription>
        </DialogHeader>
        {edits.data ? (
          <ol className="space-y-4">
            {edits.data.map((edit, index) => (
              <li key={index} className="space-y-1">
                <p className="text-muted-foreground text-xs">
                  {t("work.tasks.edited_at", {
                    time: datetime(edit.edited_at, undefined, locale),
                  })}
                </p>
                <TaskMarkdown
                  task={task}
                  markdown={edit.previous_body}
                  mentions={comment.mentions}
                />
              </li>
            ))}
          </ol>
        ) : edits.isError ? (
          <p className="text-muted-foreground text-sm">
            {t("work.tasks.load_part_failed")}
          </p>
        ) : (
          <Loading label={t("common.loading")} />
        )}
      </DialogContent>
    </Dialog>
  );
}

/** Comments, newest first (TMS-24). Whoever sees the task may write one. */
export function TaskComments({
  task,
  readOnly,
}: {
  task: WorkTaskDetail;
  /** In an archived project. */
  readOnly: boolean;
}) {
  const { t, locale } = useLocale();
  const { query, items } = useTaskComments(task.uuid);
  const [editing, setEditing] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<WorkComment | null>(null);
  const [history, setHistory] = useState<WorkComment | null>(null);
  const add = useTaskMutation((slug, body: WorkCommentInput) =>
    tasksService.addComment(slug, task.uuid, body),
  );
  const edit = useTaskMutation(
    (slug, input: { uuid: string; body: WorkCommentInput }) =>
      tasksService.editComment(slug, task.uuid, input.uuid, input.body),
  );
  const remove = useTaskMutation((slug, uuid: string) =>
    tasksService.removeComment(slug, task.uuid, uuid),
  );

  return (
    <div className="space-y-6">
      {readOnly ? null : (
        <TaskCommentForm
          task={task}
          isPending={add.isPending}
          onSubmit={(body, done) => add.mutate(body, { onSuccess: done })}
        />
      )}
      <PagedList
        query={query}
        empty={items.length ? null : t("work.tasks.no_comments")}
      >
        <ul className="space-y-5">
          {items.map((comment) => (
            <li key={comment.uuid} className="space-y-1">
              <div className="flex flex-wrap items-center gap-x-2 text-sm">
                <span className="font-medium">
                  {comment.author
                    ? `${comment.author.name} ${comment.author.surname}`
                    : t("work.tasks.deleted_user")}
                </span>
                <span
                  className="text-muted-foreground text-xs"
                  title={datetime(comment.created_at, undefined, locale)}
                >
                  {relativeDatetime(comment.created_at, locale)}
                </span>
                {comment.edited_at ? (
                  <Button
                    type="button"
                    variant="link"
                    className="text-muted-foreground h-auto p-0 text-xs"
                    onClick={() => setHistory(comment)}
                  >
                    {t("work.tasks.edited")}
                  </Button>
                ) : null}
                {editing === comment.uuid ? null : (
                  <span className="ms-auto flex">
                    {comment.can_edit ? (
                      <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        className="size-7"
                        aria-label={t("work.tasks.actions.edit_comment")}
                        onClick={() => setEditing(comment.uuid)}
                      >
                        <Pencil className="size-3.5" />
                      </Button>
                    ) : null}
                    {comment.can_delete ? (
                      <Button
                        type="button"
                        size="icon"
                        variant="ghost"
                        className="size-7"
                        aria-label={t("work.tasks.actions.delete_comment")}
                        onClick={() => setDeleting(comment)}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    ) : null}
                  </span>
                )}
              </div>
              {editing === comment.uuid ? (
                <TaskCommentForm
                  task={task}
                  comment={comment}
                  isPending={edit.isPending}
                  onSubmit={(body) =>
                    edit.mutate(
                      { uuid: comment.uuid, body },
                      { onSuccess: () => setEditing(null) },
                    )
                  }
                  onCancel={() => setEditing(null)}
                />
              ) : (
                <TaskMarkdown
                  task={task.uuid}
                  markdown={comment.body}
                  mentions={comment.mentions}
                />
              )}
            </li>
          ))}
        </ul>
      </PagedList>
      {history ? (
        <EditsDialog
          task={task.uuid}
          comment={history}
          onClose={() => setHistory(null)}
        />
      ) : null}
      <ConfirmDialog
        open={Boolean(deleting)}
        title={t("work.tasks.delete_comment_title")}
        description={t("work.tasks.delete_comment_description")}
        confirmLabel={t("work.tasks.actions.delete")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setDeleting(null)}
        onConfirm={() => {
          if (deleting) {
            remove.mutate(deleting.uuid, {
              onSuccess: () =>
                appToast.success(t("work.tasks.toast.comment_deleted")),
              onSettled: () => setDeleting(null),
            });
          }
        }}
      />
    </div>
  );
}
