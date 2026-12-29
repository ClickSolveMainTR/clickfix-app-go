"use client";

import { CircleCheck, Link2, ListPlus, X } from "lucide-react";
import { useMemo, useState } from "react";

import { AppDialog } from "@/components/dialogs/app-dialog";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { TaskCreateDialog } from "@/features/work/components/task-create-dialog";
import { ItemChip, TaskLink } from "@/features/work/components/task-parts";
import {
  useProject,
  useSearchProjects,
} from "@/features/work/hooks/use-projects";
import {
  requestTasksKey,
  useAddRequestTask,
  useRemoveRequestTask,
  useRequestTasks,
} from "@/features/work/hooks/use-requests";
import { useSearchTasks } from "@/features/work/hooks/use-tasks";
import { useWorkLive } from "@/features/work/hooks/use-work-live";
import { taskProgressState } from "@/features/work/lib/task-progress";
import type {
  WorkRequestTarget,
  WorkRequestTasks,
  WorkTaskProgress,
} from "@/features/work/types";
import { RealtimeChannels } from "@/lib/realtime";
import { useLocale } from "@/providers/locale-provider";

/** "Görev bitti", or how many are. Nothing without tasks (TMS-51). */
export function TaskProgressBadge({
  progress,
}: {
  progress: WorkTaskProgress;
}) {
  const { t } = useLocale();
  const state = taskProgressState(progress);
  if (state === "none") return null;
  if (state === "open") {
    return (
      <Badge variant="secondary">
        {t("work.request_tasks.progress", {
          done: progress.done + progress.cancelled,
          total: progress.total,
        })}
      </Badge>
    );
  }
  const many = progress.total > 1 ? "_many" : "";
  return (
    <Badge
      variant={state === "done" ? "success" : "secondary"}
      className="gap-1"
    >
      {state === "done" ? <CircleCheck className="size-3" /> : null}
      {t(`work.request_tasks.${state}${many}`)}
    </Badge>
  );
}

/** Reads the tasks of a request again when this one changes. */
function TaskLive({
  task,
  conversation,
}: {
  task: string;
  conversation: string;
}) {
  const { active } = useActiveOrganization();
  useWorkLive(
    active?.uuid ? RealtimeChannels.workTask(active.uuid, task) : null,
    [requestTasksKey(active?.slug ?? "", conversation)],
    { events: ["work.task.changed"] },
  );
  return null;
}

type Mode = "open" | "link";

/** Picks the project, then opens the task form or links one of its tasks. */
function RequestTaskDialog({
  mode,
  conversation,
  subject,
  target,
  linked,
  onClose,
}: {
  mode: Mode;
  conversation: string;
  subject: string;
  target: WorkRequestTarget;
  /** Tasks the request has already. */
  linked: string[];
  onClose: () => void;
}) {
  const { t } = useLocale();
  const [picked, setPicked] = useState<string | null>(null);
  const [task, setTask] = useState("");
  const [confirmed, setConfirmed] = useState(false);
  const projectUUID = picked ?? target.project?.uuid ?? "";
  const project = useProject(confirmed ? projectUUID : "");
  const searchProjects = useSearchProjects();
  const searchTasks = useSearchTasks(projectUUID, linked);
  const add = useAddRequestTask(conversation);
  const source = useMemo(
    () => ({ title: subject.slice(0, 300), request_uuid: conversation }),
    [conversation, subject],
  );
  const refused =
    project.data && (!project.data.can_edit || project.data.archived_at);

  if (project.data && !refused) {
    return (
      <TaskCreateDialog
        project={project.data}
        source={source}
        onClose={onClose}
      />
    );
  }
  const opening = mode === "open";
  return (
    <AppDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(`work.request_tasks.${mode}_title`)}
      description={t(`work.request_tasks.${mode}_description`)}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          {opening ? (
            <Button
              type="button"
              disabled={!projectUUID || (confirmed && project.isLoading)}
              onClick={() => setConfirmed(true)}
            >
              {t("work.request_tasks.continue")}
            </Button>
          ) : (
            <Button
              type="button"
              disabled={!task || add.isPending}
              onClick={() => add.mutate(task, { onSuccess: onClose })}
            >
              {t("work.request_tasks.link")}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-4">
        <div className="grid gap-1.5">
          <Label htmlFor="request-task-project">
            {t("work.requests.fields.project")}
          </Label>
          <AsyncCombobox
            id="request-task-project"
            value={projectUUID}
            onValueChange={(uuid) => {
              setPicked(uuid);
              setTask("");
              setConfirmed(false);
            }}
            loadOptions={searchProjects}
            initialOptions={
              target.project
                ? [
                    {
                      value: target.project.uuid,
                      label: `${target.project.key} · ${target.project.name}`,
                    },
                  ]
                : undefined
            }
            placeholder={t("work.requests.fields.project_placeholder")}
          />
          {refused || project.isError ? (
            <p role="alert" className="text-destructive text-xs">
              {t(
                refused
                  ? "work.request_tasks.no_access"
                  : "work.projects.load_one_failed",
              )}
            </p>
          ) : picked === null || picked === target.project?.uuid ? (
            <p className="text-muted-foreground text-xs">
              {t(
                target.project
                  ? `work.request_tasks.target.${target.by}`
                  : "work.request_tasks.target.hidden",
              )}
            </p>
          ) : null}
        </div>
        {!opening && projectUUID ? (
          <div className="grid gap-1.5">
            <Label htmlFor="request-task">{t("work.request_tasks.task")}</Label>
            <AsyncCombobox
              key={projectUUID}
              id="request-task"
              value={task}
              onValueChange={setTask}
              loadOptions={searchTasks}
              placeholder={t("work.request_tasks.task_placeholder")}
            />
          </div>
        ) : null}
      </div>
    </AppDialog>
  );
}

function TaskList({
  conversation,
  tasks,
}: {
  conversation: string;
  tasks: WorkRequestTasks;
}) {
  const { t } = useLocale();
  const remove = useRemoveRequestTask(conversation);
  const [unlinking, setUnlinking] = useState<{
    uuid: string;
    code: string;
  } | null>(null);
  const hidden = tasks.progress.total - tasks.items.length;
  return (
    <>
      {tasks.items.length ? (
        <ul className="space-y-1">
          {tasks.items.map((task) => (
            <li key={task.uuid} className="flex items-start gap-1">
              <TaskLive task={task.uuid} conversation={conversation} />
              <span className="flex min-w-0 flex-1 flex-col">
                <TaskLink task={task} />
                <ItemChip item={task.status} />
              </span>
              {tasks.target ? (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="size-6 shrink-0"
                  disabled={remove.isPending}
                  title={t("work.request_tasks.unlink", { code: task.code })}
                  aria-label={t("work.request_tasks.unlink", {
                    code: task.code,
                  })}
                  onClick={() =>
                    setUnlinking({ uuid: task.uuid, code: task.code })
                  }
                >
                  <X className="size-3.5" />
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {hidden > 0 ? (
        <p className="text-muted-foreground text-xs">
          {t("work.request_tasks.hidden", { count: hidden })}
        </p>
      ) : null}
      <ConfirmDialog
        open={Boolean(unlinking)}
        title={t("work.request_tasks.unlink_confirm_title", {
          code: unlinking?.code ?? "",
        })}
        description={t("work.request_tasks.unlink_confirm_description")}
        confirmLabel={t("work.request_tasks.unlink_confirm")}
        isPending={remove.isPending}
        onCancel={() => setUnlinking(null)}
        onConfirm={() => {
          if (!unlinking) return;
          remove.mutate(unlinking.uuid, {
            onSettled: () => setUnlinking(null),
          });
        }}
      />
    </>
  );
}

/**
 * The tasks of a request in the inbox (TMS-51). Finished tasks do not resolve
 * the request; the agent does that after telling the customer.
 */
export function RequestTasks({
  conversation,
  subject,
}: {
  conversation: string;
  subject: string;
}) {
  const { t } = useLocale();
  const query = useRequestTasks(conversation);
  const [mode, setMode] = useState<Mode | null>(null);
  const tasks = query.data;
  if (query.isError && !tasks) {
    return (
      <p role="alert" className="text-destructive text-xs">
        {t("work.request_tasks.load_failed")}
      </p>
    );
  }
  if (!tasks || (!tasks.progress.total && !tasks.target)) return null;
  const start = (next: Mode) => {
    // The department may have changed since: it says where the task goes.
    void query.refetch();
    setMode(next);
  };
  return (
    <div className="space-y-2 border-t pt-2">
      <div className="flex items-center gap-2">
        <h4 className="text-muted-foreground text-xs">
          {t("work.request_tasks.title")}
        </h4>
        <span className="ml-auto">
          <TaskProgressBadge progress={tasks.progress} />
        </span>
      </div>
      <TaskList conversation={conversation} tasks={tasks} />
      {tasks.target ? (
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => start("open")}
          >
            <ListPlus className="size-4" />
            {t("work.request_tasks.open")}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => start("link")}
          >
            <Link2 className="size-4" />
            {t("work.request_tasks.link")}
          </Button>
        </div>
      ) : null}
      {mode && tasks.target ? (
        <RequestTaskDialog
          mode={mode}
          conversation={conversation}
          subject={subject}
          target={tasks.target}
          linked={tasks.items.map((task) => task.uuid)}
          onClose={() => setMode(null)}
        />
      ) : null}
    </div>
  );
}
