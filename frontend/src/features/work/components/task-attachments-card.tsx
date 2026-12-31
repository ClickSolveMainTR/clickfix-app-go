"use client";

import { FileWarning, Paperclip, Trash2, Upload } from "lucide-react";
import { useRef, useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { PagedList } from "@/features/work/components/task-parts";
import {
  useTaskAttachments,
  useTaskMutation,
} from "@/features/work/hooks/use-tasks";
import { tasksService } from "@/features/work/services/tasks.service";
import type { WorkTaskAttachment, WorkTaskDetail } from "@/features/work/types";
import { fileSize, relativeDatetime } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Files of a task (TMS-25). A quarantined one is listed but cannot be opened. */
export function TaskAttachmentsCard({ task }: { task: WorkTaskDetail }) {
  const { t, locale } = useLocale();
  const { query, items, total } = useTaskAttachments(task.uuid);
  const input = useRef<HTMLInputElement>(null);
  const [deleting, setDeleting] = useState<WorkTaskAttachment | null>(null);
  const upload = useTaskMutation(async (slug, files: File[]) => {
    // One by one: each counts against the quota before the next.
    for (const file of files) await tasksService.upload(slug, task.uuid, file);
  });
  const open = useTaskMutation((slug, uuid: string) =>
    tasksService.openAttachment(slug, task.uuid, uuid),
  );
  const remove = useTaskMutation((slug, uuid: string) =>
    tasksService.removeAttachment(slug, task.uuid, uuid),
  );

  return (
    <EntitySectionCard
      title={t("work.tasks.attachments_title")}
      badge={total || undefined}
      actions={
        task.can_edit ? (
          <>
            <input
              ref={input}
              type="file"
              multiple
              hidden
              onChange={(event) => {
                const files = Array.from(event.target.files ?? []);
                event.target.value = "";
                if (files.length) upload.mutate(files);
              }}
            />
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={upload.isPending}
              onClick={() => input.current?.click()}
            >
              <Upload className="size-4" />
              {t(
                upload.isPending
                  ? "work.tasks.uploading"
                  : "work.tasks.actions.upload",
              )}
            </Button>
          </>
        ) : null
      }
    >
      <PagedList
        query={query}
        empty={items.length ? null : t("work.tasks.no_attachments")}
      >
        <ul className="divide-y rounded-md border">
          {items.map((file) => (
            <li key={file.uuid} className="flex items-center gap-3 px-3 py-2">
              {file.quarantined ? (
                <FileWarning className="text-destructive size-4 shrink-0" />
              ) : (
                <Paperclip className="text-muted-foreground size-4 shrink-0" />
              )}
              <div className="min-w-0 flex-1">
                {file.quarantined ? (
                  <p className="truncate text-sm">{file.filename}</p>
                ) : (
                  <Button
                    type="button"
                    variant="link"
                    className="h-auto max-w-full justify-start p-0"
                    onClick={() => open.mutate(file.uuid)}
                  >
                    <span className="truncate">{file.filename}</span>
                  </Button>
                )}
                <p className="text-muted-foreground text-xs">
                  {fileSize(file.size_bytes)}
                  {file.uploader
                    ? ` · ${file.uploader.name} ${file.uploader.surname}`
                    : ""}
                  {` · ${relativeDatetime(file.created_at, locale)}`}
                </p>
              </div>
              {file.quarantined ? (
                <Badge
                  variant="danger"
                  title={t("work.tasks.quarantined_hint")}
                >
                  {t("work.tasks.quarantined")}
                </Badge>
              ) : null}
              {file.can_delete ? (
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  aria-label={t("work.tasks.actions.delete_file", {
                    name: file.filename,
                  })}
                  onClick={() => setDeleting(file)}
                >
                  <Trash2 className="size-4" />
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      </PagedList>
      <ConfirmDialog
        open={Boolean(deleting)}
        title={t("work.tasks.delete_file_title")}
        description={t("work.tasks.delete_file_description", {
          name: deleting?.filename ?? "",
        })}
        confirmLabel={t("work.tasks.actions.delete")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setDeleting(null)}
        onConfirm={() => {
          if (deleting) {
            remove.mutate(deleting.uuid, {
              onSuccess: () =>
                appToast.success(t("work.tasks.toast.attachment_deleted")),
              onSettled: () => setDeleting(null),
            });
          }
        }}
      />
    </EntitySectionCard>
  );
}
