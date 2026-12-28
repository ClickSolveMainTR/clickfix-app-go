"use client";

import { ListPlus } from "lucide-react";
import Link from "next/link";
import { useMemo, useState } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { routes } from "@/config/routes";
import { TaskCreateDialog } from "@/features/work/components/task-create-dialog";
import {
  useProject,
  useProjectsList,
} from "@/features/work/hooks/use-projects";
import { useMessageTasks, useTaskRefs } from "@/features/work/hooks/use-tasks";
import { useWorkOverview } from "@/features/work/hooks/use-work";
import { taskCodes } from "@/features/work/lib/task-text";
import type { WorkTaskRef } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** What one request takes at once. */
const MAX = 50;

type Message = { uuid: string; body: string };

/**
 * The tasks behind the messages of a chat (TMS-43): those whose code a message
 * names and those opened from it. Without the work module `enabled` is false.
 */
export function useChatTasks(messages: Message[]) {
  const enabled = useWorkOverview().isSuccess;
  // The newest messages are the ones on screen.
  const recent = useMemo(
    () => (enabled ? messages.slice(-MAX) : []),
    [enabled, messages],
  );
  const codes = useMemo(
    () => taskCodes(recent.map((m) => m.body).join("\n")),
    [recent],
  );
  const named = useTaskRefs(codes);
  const opened = useMessageTasks(
    useMemo(() => recent.map((m) => m.uuid), [recent]),
  );
  const of = (message: Message): WorkTaskRef[] => {
    const inText = new Set(taskCodes(message.body));
    const found = [
      ...(opened.data ?? []).filter((t) => t.message_uuid === message.uuid),
      ...(named.data ?? []).filter((t) => inText.has(t.code)),
    ];
    return [...new Map(found.map((t) => [t.uuid, t])).values()];
  };
  return { enabled, of };
}

/** A preview of each task: its code and title, as a link. */
export function TaskPreviews({ tasks }: { tasks: WorkTaskRef[] }) {
  if (!tasks.length) return null;
  return (
    <ul className="flex max-w-full flex-col gap-1">
      {tasks.map((task) => (
        <li key={task.uuid} className="max-w-full">
          <Link
            href={routes.cms.workTask(task.uuid)}
            className="bg-card hover:bg-muted text-foreground focus-visible:ring-ring flex max-w-full items-center gap-2 rounded-md border px-2.5 py-1.5 text-xs focus-visible:ring-2 focus-visible:outline-none"
          >
            <span className="text-signal-text shrink-0 font-semibold">
              {task.code}
            </span>
            <span className="truncate">{task.title}</span>
          </Link>
        </li>
      ))}
    </ul>
  );
}

export function CreateTaskButton({ onClick }: { onClick: () => void }) {
  const { t } = useLocale();
  return (
    <button
      type="button"
      onClick={onClick}
      className="text-muted-foreground hover:text-foreground focus-visible:ring-ring flex items-center gap-1 rounded text-[11px] focus-visible:ring-2 focus-visible:outline-none"
    >
      <ListPlus className="size-3" />
      {t("work.chat_task.open")}
    </button>
  );
}

/** Picks the project, then opens the task form filled from the message. */
export function TaskFromMessageDialog({
  message,
  onClose,
}: {
  message: Message;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const projects = useProjectsList({ limit: 100, offset: 0 });
  const [picked, setPicked] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const project = useProject(confirmed ? picked : "");
  const source = useMemo(
    () => ({
      title: message.body.trim().split("\n")[0]!.slice(0, 300),
      description: message.body,
      source_message_uuid: message.uuid,
    }),
    [message.body, message.uuid],
  );

  if (project.data) {
    return (
      <TaskCreateDialog
        project={project.data}
        source={source}
        onClose={onClose}
        onCreated={(task) =>
          appToast.success(t("work.chat_task.created", { code: task.code }))
        }
      />
    );
  }
  return (
    <Dialog open onOpenChange={(open) => (open ? null : onClose())}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("work.chat_task.title")}</DialogTitle>
          <DialogDescription>
            {t("work.chat_task.description")}
          </DialogDescription>
        </DialogHeader>
        {projects.isError || project.isError ? (
          <p role="alert" className="text-destructive text-sm">
            {t("work.chat_task.load_failed")}
          </p>
        ) : null}
        <Select
          value={picked}
          onValueChange={(value) => {
            setPicked(value);
            setConfirmed(false);
          }}
        >
          <SelectTrigger
            className="w-full"
            aria-label={t("work.chat_task.project")}
          >
            <SelectValue placeholder={t("work.chat_task.project")} />
          </SelectTrigger>
          <SelectContent>
            {(projects.data?.items ?? []).map((p) => (
              <SelectItem key={p.uuid} value={p.uuid}>
                {p.key} · {p.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button
            type="button"
            disabled={!picked || (confirmed && project.isLoading)}
            onClick={() => setConfirmed(true)}
          >
            {t("work.chat_task.continue")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
