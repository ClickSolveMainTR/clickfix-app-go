"use client";

import { format } from "date-fns";
import { Pencil, Plus, Trash2, X } from "lucide-react";
import Link from "next/link";
import { useCallback, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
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
import { Progress } from "@/components/ui/progress";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { MilestoneDialog } from "@/features/work/components/milestone-dialog";
import {
  useDeleteMilestone,
  useMilestone,
  useMilestones,
  useSetTaskMilestone,
} from "@/features/work/hooks/use-milestones";
import {
  milestoneOverdue,
  milestonePercent,
} from "@/features/work/lib/milestone";
import { tasksService } from "@/features/work/services/tasks.service";
import type { WorkMilestone } from "@/features/work/types";
import { date } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** "Milestone" tab of a project: progress and the linked tasks (TMS-33). */
export function ProjectMilestonesTab({ project }: { project: string }) {
  const { t } = useLocale();
  const query = useMilestones(project);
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
  const selected = list.items.find((m) => m.uuid === picked) ?? list.items[0];

  return (
    <div className="space-y-4">
      {list.can_manage ? (
        <Button type="button" size="sm" onClick={() => setCreating(true)}>
          <Plus className="size-4" />
          {t("work.milestones.actions.add")}
        </Button>
      ) : null}
      {list.items.length === 0 ? (
        <p className="text-muted-foreground text-sm">
          {t("work.milestones.empty")}
        </p>
      ) : (
        <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {list.items.map((milestone) => (
            <li key={milestone.uuid}>
              <MilestoneCard
                milestone={milestone}
                unit={list.unit}
                selected={milestone.uuid === selected?.uuid}
                onSelect={() => setPicked(milestone.uuid)}
              />
            </li>
          ))}
        </ul>
      )}
      {selected ? (
        <MilestonePanel
          key={selected.uuid}
          project={project}
          milestone={selected}
          canManage={list.can_manage}
          canEdit={list.can_edit}
          onSaved={setPicked}
        />
      ) : null}
      {creating ? (
        <MilestoneDialog
          project={project}
          onClose={() => setCreating(false)}
          onSaved={setPicked}
        />
      ) : null}
    </div>
  );
}

function MilestoneCard({
  milestone,
  unit,
  selected,
  onSelect,
}: {
  milestone: WorkMilestone;
  unit: "tasks" | "points";
  selected: boolean;
  onSelect: () => void;
}) {
  const { t, locale } = useLocale();
  const percent = milestonePercent(milestone, unit);
  const overdue = milestoneOverdue(milestone, format(new Date(), "yyyy-MM-dd"));
  return (
    <button
      type="button"
      aria-pressed={selected}
      onClick={onSelect}
      className={`hover:bg-muted/50 h-full w-full space-y-2 rounded-lg border p-3 text-left ${
        selected ? "border-primary" : ""
      }`}
    >
      <span className="flex items-start justify-between gap-2">
        <span className="font-medium break-words">{milestone.name}</span>
        {percent === 100 ? (
          <Badge variant="secondary">{t("work.milestones.completed")}</Badge>
        ) : overdue ? (
          <Badge variant="danger">{t("work.milestones.overdue")}</Badge>
        ) : null}
      </span>
      <span className="text-muted-foreground block text-xs">
        {milestone.due_date
          ? date(milestone.due_date, "d MMM yyyy", locale)
          : t("work.milestones.no_due_date")}
      </span>
      <Progress
        value={percent}
        aria-label={t("work.milestones.progress_label")}
      />
      <span className="text-muted-foreground block text-xs">
        {percent}%{" · "}
        {unit === "points" && milestone.points > 0
          ? t("work.milestones.progress_points", {
              done: milestone.done_points,
              total: milestone.points,
            })
          : t("work.milestones.progress_tasks", {
              done: milestone.done_tasks,
              total: milestone.tasks,
            })}
      </span>
    </button>
  );
}

function MilestonePanel({
  project,
  milestone,
  canManage,
  canEdit,
  onSaved,
}: {
  project: string;
  milestone: WorkMilestone;
  canManage: boolean;
  canEdit: boolean;
  onSaved: (uuid: string) => void;
}) {
  const { t } = useLocale();
  const slug = useActiveOrganization().active?.slug ?? "";
  const detailQuery = useMilestone(milestone.uuid);
  const detail = detailQuery.data;
  const remove = useDeleteMilestone();
  const setTask = useSetTaskMilestone();
  const [editing, setEditing] = useState(false);
  const [deleting, setDeleting] = useState(false);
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

  return (
    <>
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="space-y-1">
              <CardTitle>{milestone.name}</CardTitle>
              {milestone.description ? (
                <p className="text-sm whitespace-pre-wrap">
                  {milestone.description}
                </p>
              ) : null}
              <CardDescription>
                {t("work.milestones.scope_description")}
              </CardDescription>
            </div>
            {canManage ? (
              <div className="flex gap-2">
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  aria-label={t("work.milestones.actions.edit")}
                  onClick={() => setEditing(true)}
                >
                  <Pencil className="size-4" />
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  aria-label={t("work.milestones.actions.delete")}
                  onClick={() => setDeleting(true)}
                >
                  <Trash2 className="size-4" />
                </Button>
              </div>
            ) : null}
          </div>
        </CardHeader>
        <CardContent className="space-y-3">
          <p className="text-sm font-medium">
            {t("work.milestones.scope_title")}
          </p>
          {canEdit ? (
            <AsyncCombobox
              value=""
              onValueChange={(task) => {
                if (task) setTask.mutate({ task, milestone: milestone.uuid });
              }}
              loadOptions={searchTasks}
              placeholder={t("work.milestones.add_task")}
              aria-label={t("work.milestones.add_task")}
            />
          ) : null}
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
          ) : detail.tasks.length === 0 ? (
            <p className="text-muted-foreground text-sm">
              {t("work.milestones.no_tasks")}
            </p>
          ) : (
            <ul className="divide-y">
              {detail.tasks.map((task) => (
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
                  <Badge variant="secondary">{task.status_name}</Badge>
                  {canEdit ? (
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon"
                      aria-label={t("work.milestones.actions.remove_task")}
                      disabled={setTask.isPending}
                      onClick={() =>
                        setTask.mutate({ task: task.uuid, milestone: null })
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
        <MilestoneDialog
          project={project}
          milestone={milestone}
          onClose={() => setEditing(false)}
          onSaved={onSaved}
        />
      ) : null}
      <ConfirmDialog
        open={deleting}
        title={t("work.milestones.confirm.delete_title")}
        description={t("work.milestones.confirm.delete_text")}
        confirmLabel={t("work.milestones.confirm.delete_action")}
        variant="destructive"
        isPending={remove.isPending}
        onConfirm={() =>
          remove.mutate(milestone.uuid, {
            onSettled: () => setDeleting(false),
          })
        }
        onCancel={() => setDeleting(false)}
      />
    </>
  );
}
