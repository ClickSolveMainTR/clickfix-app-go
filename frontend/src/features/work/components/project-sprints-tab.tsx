"use client";

import { Pencil, Play, Plus, Square, Trash2, X } from "lucide-react";
import Link from "next/link";
import { useCallback, useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { SprintBurndown } from "@/features/work/components/sprint-burndown";
import { SprintDialog } from "@/features/work/components/sprint-dialog";
import {
  useCloseSprint,
  useDeleteSprint,
  useSetTaskSprint,
  useSprint,
  useSprints,
  useStartSprint,
} from "@/features/work/hooks/use-sprints";
import { tasksService } from "@/features/work/services/tasks.service";
import type { WorkSprint } from "@/features/work/types";
import { date } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** "Sprint" tab of a project: its sprints, the scope and burndown of one (TMS-32). */
export function ProjectSprintsTab({ project }: { project: string }) {
  const { t } = useLocale();
  const query = useSprints(project);
  const list = query.data;
  const [picked, setPicked] = useState("");
  const [creating, setCreating] = useState(false);
  if (!list)
    return query.isError ? (
      <ErrorState
        className="py-6"
        title={t("common.error_generic")}
        onRetry={() => void query.refetch()}
      />
    ) : (
      <Loading label={t("common.loading")} />
    );
  // The active sprint comes first to mind, else the first of the list.
  const selected =
    list.items.find((s) => s.uuid === picked) ??
    list.items.find((s) => s.status === "active") ??
    list.items[0];

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-2">
        {list.items.map((sprint) => (
          <Button
            key={sprint.uuid}
            type="button"
            size="sm"
            variant={sprint.uuid === selected?.uuid ? "default" : "outline"}
            onClick={() => setPicked(sprint.uuid)}
          >
            {sprint.name}
            <span className="text-xs opacity-70">
              {t(`work.sprints.status.${sprint.status}`)}
            </span>
          </Button>
        ))}
        {list.can_manage ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => setCreating(true)}
          >
            <Plus className="size-4" />
            {t("work.sprints.actions.add")}
          </Button>
        ) : null}
      </div>
      {selected ? (
        <SprintPanel
          key={selected.uuid}
          project={project}
          sprint={selected}
          unit={list.unit}
          canManage={list.can_manage}
          canEdit={list.can_edit}
        />
      ) : (
        <p className="text-muted-foreground text-sm">
          {t("work.sprints.empty")}
        </p>
      )}
      {creating ? (
        <SprintDialog project={project} onClose={() => setCreating(false)} />
      ) : null}
    </div>
  );
}

function SprintPanel({
  project,
  sprint,
  unit,
  canManage,
  canEdit,
}: {
  project: string;
  sprint: WorkSprint;
  unit: "tasks" | "points";
  canManage: boolean;
  canEdit: boolean;
}) {
  const { t, locale } = useLocale();
  const slug = useActiveOrganization().active?.slug ?? "";
  const detailQuery = useSprint(sprint.uuid);
  const detail = detailQuery.data;
  const start = useStartSprint();
  const close = useCloseSprint();
  const remove = useDeleteSprint();
  const setTask = useSetTaskSprint();
  const [editing, setEditing] = useState(false);
  const [confirm, setConfirm] = useState<"close" | "backlog" | "delete" | null>(
    null,
  );
  const open = sprint.status !== "closed";
  const searchTasks = useCallback(
    async (q: string) => {
      const page = await tasksService.list(slug, project, {
        limit: 20,
        q: q || undefined,
      });
      return page.items.map((item) => ({
        value: item.uuid,
        label: `${item.code} ${item.title}`,
      }));
    },
    [project, slug],
  );
  const done = () => setConfirm(null);
  const run = () => {
    if (confirm === "delete") {
      remove.mutate(sprint.uuid, { onSettled: done });
      return;
    }
    close.mutate(
      { uuid: sprint.uuid, toBacklog: confirm === "backlog" },
      {
        // Without a next sprint the person is asked about the backlog.
        onSuccess: done,
        onError: (error) =>
          setConfirm(
            (error as { code?: string }).code === "WORK_SPRINT_NO_NEXT"
              ? "backlog"
              : null,
          ),
      },
    );
  };

  return (
    <>
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="space-y-1">
              <CardTitle>{sprint.name}</CardTitle>
              <CardDescription>
                {date(sprint.start_date, "d MMM yyyy", locale)} /{" "}
                {date(sprint.end_date, "d MMM yyyy", locale)}
                {" · "}
                {t("work.sprints.progress_tasks", {
                  done: sprint.done_tasks,
                  total: sprint.tasks,
                })}
                {unit === "points"
                  ? ` · ${t("work.sprints.progress_points", {
                      done: sprint.done_points,
                      total: sprint.points,
                    })}`
                  : ""}
              </CardDescription>
              {sprint.goal ? <p className="text-sm">{sprint.goal}</p> : null}
            </div>
            {canManage && open ? (
              <div className="flex flex-wrap gap-2">
                {sprint.status === "planned" ? (
                  <Button
                    type="button"
                    disabled={start.isPending}
                    onClick={() => start.mutate(sprint.uuid)}
                  >
                    <Play className="size-4" />
                    {t("work.sprints.actions.start")}
                  </Button>
                ) : (
                  <Button type="button" onClick={() => setConfirm("close")}>
                    <Square className="size-4" />
                    {t("work.sprints.actions.close")}
                  </Button>
                )}
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  aria-label={t("work.sprints.actions.edit")}
                  onClick={() => setEditing(true)}
                >
                  <Pencil className="size-4" />
                </Button>
                {sprint.status === "planned" ? (
                  <Button
                    type="button"
                    variant="outline"
                    size="icon"
                    aria-label={t("work.sprints.actions.delete")}
                    onClick={() => setConfirm("delete")}
                  >
                    <Trash2 className="size-4" />
                  </Button>
                ) : null}
              </div>
            ) : null}
          </div>
        </CardHeader>
        <CardContent>
          {!detail ? (
            detailQuery.isError ? (
              <ErrorState
                className="py-6"
                title={t("common.error_generic")}
                onRetry={() => void detailQuery.refetch()}
              />
            ) : (
              <Loading label={t("common.loading")} />
            )
          ) : (
            <SprintBurndown detail={detail} unit={unit} />
          )}
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t("work.sprints.scope_title")}</CardTitle>
          <CardDescription>
            {t(
              open
                ? "work.sprints.scope_description"
                : "work.sprints.scope_closed",
            )}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          {canEdit && open ? (
            <AsyncCombobox
              value=""
              onValueChange={(task) => {
                if (task) setTask.mutate({ task, sprint: sprint.uuid });
              }}
              loadOptions={searchTasks}
              placeholder={t("work.sprints.add_task")}
              aria-label={t("work.sprints.add_task")}
            />
          ) : null}
          {detail && detail.tasks.length === 0 ? (
            <p className="text-muted-foreground text-sm">
              {t("work.sprints.no_tasks")}
            </p>
          ) : (
            <ul className="divide-y">
              {detail?.tasks.map((task) => (
                <li
                  key={task.uuid}
                  className="flex flex-wrap items-center gap-2 py-2 text-sm"
                >
                  <Link
                    href={`/work/tasks/${task.uuid}`}
                    className="min-w-0 flex-1 truncate hover:underline"
                  >
                    {task.code} {task.title}
                  </Link>
                  {task.assignee ? (
                    <span className="text-muted-foreground">
                      {task.assignee.name} {task.assignee.surname}
                    </span>
                  ) : null}
                  {task.story_points !== null ? (
                    <Badge variant="outline">{task.story_points}</Badge>
                  ) : null}
                  <Badge variant="secondary">{task.status_name}</Badge>
                  {canEdit && open ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      aria-label={t("work.sprints.actions.remove_task")}
                      disabled={setTask.isPending}
                      onClick={() =>
                        setTask.mutate({ task: task.uuid, sprint: null })
                      }
                    >
                      <X className="size-4" />
                    </Button>
                  ) : null}
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>
      {editing ? (
        <SprintDialog
          project={project}
          sprint={sprint}
          onClose={() => setEditing(false)}
        />
      ) : null}
      <ConfirmDialog
        open={confirm !== null}
        title={t(`work.sprints.confirm.${confirm ?? "close"}_title`)}
        description={t(`work.sprints.confirm.${confirm ?? "close"}_text`)}
        confirmLabel={t(`work.sprints.confirm.${confirm ?? "close"}_action`)}
        variant={confirm === "delete" ? "destructive" : "default"}
        isPending={close.isPending || remove.isPending}
        onConfirm={run}
        onCancel={done}
      />
    </>
  );
}
