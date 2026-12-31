"use client";

import { Pencil, Plus, Trash2, X } from "lucide-react";
import Link from "next/link";
import { useCallback, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { routes } from "@/config/routes";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  useDeleteGoal,
  useGoal,
  useLinkGoalMilestone,
  useLinkGoalTask,
} from "@/features/work/hooks/use-goals";
import { useMilestones } from "@/features/work/hooks/use-milestones";
import { useProjectsList } from "@/features/work/hooks/use-projects";
import { tasksService } from "@/features/work/services/tasks.service";
import type { WorkGoal } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

/** The selected goal: what is linked to it, and linking more (TMS-34). */
export function GoalPanel({
  goal,
  onAddBelow,
  onEdit,
}: {
  goal: WorkGoal;
  onAddBelow: () => void;
  onEdit: () => void;
}) {
  const { t } = useLocale();
  const detailQuery = useGoal(goal.uuid);
  const detail = detailQuery.data;
  const remove = useDeleteGoal();
  const linkTask = useLinkGoalTask();
  const linkMilestone = useLinkGoalMilestone();
  const [deleting, setDeleting] = useState(false);

  const unlink = (label: string, run: () => void, pending: boolean) =>
    goal.can_manage ? (
      <Button
        type="button"
        variant="ghost"
        size="icon"
        aria-label={label}
        disabled={pending}
        onClick={run}
      >
        <X className="size-4" />
      </Button>
    ) : null;

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-1">
            <CardTitle>{goal.name}</CardTitle>
            {goal.description ? (
              <p className="text-sm whitespace-pre-wrap">{goal.description}</p>
            ) : null}
            <CardDescription>{t("work.goals.progress_hint")}</CardDescription>
          </div>
          {goal.can_manage ? (
            <div className="flex gap-2">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={onAddBelow}
              >
                <Plus className="size-4" />
                {t("work.goals.actions.add_below")}
              </Button>
              <Button
                type="button"
                variant="outline"
                size="icon"
                aria-label={t("work.goals.actions.edit")}
                onClick={onEdit}
              >
                <Pencil className="size-4" />
              </Button>
              <Button
                type="button"
                variant="outline"
                size="icon"
                aria-label={t("work.goals.actions.delete")}
                onClick={() => setDeleting(true)}
              >
                <Trash2 className="size-4" />
              </Button>
            </div>
          ) : null}
        </div>
      </CardHeader>
      <CardContent className="space-y-4">
        {goal.can_manage ? <GoalLinker goal={goal} /> : null}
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
          <>
            {detail.tasks.length + detail.milestones.length === 0 ? (
              <p className="text-muted-foreground text-sm">
                {t("work.goals.no_links")}
              </p>
            ) : (
              <ul className="divide-y">
                {detail.milestones.map((m) => (
                  <li
                    key={m.uuid}
                    className="flex items-center gap-2 py-2 text-sm"
                  >
                    <span className="min-w-0 flex-1 truncate">
                      {m.name} · {m.project_name}
                    </span>
                    <span className="text-muted-foreground">{m.progress}%</span>
                    {unlink(
                      t("work.goals.actions.unlink"),
                      () =>
                        linkMilestone.mutate({
                          goal: goal.uuid,
                          item: m.uuid,
                          linked: false,
                        }),
                      linkMilestone.isPending,
                    )}
                  </li>
                ))}
                {detail.tasks.map((task) => (
                  <li
                    key={task.uuid}
                    className="flex items-center gap-2 py-2 text-sm"
                  >
                    <Link
                      href={routes.cms.workTask(task.uuid)}
                      className={`min-w-0 flex-1 truncate hover:underline ${
                        task.done ? "text-muted-foreground line-through" : ""
                      }`}
                    >
                      {task.code} {task.title}
                    </Link>
                    {unlink(
                      t("work.goals.actions.unlink"),
                      () =>
                        linkTask.mutate({
                          goal: goal.uuid,
                          item: task.uuid,
                          linked: false,
                        }),
                      linkTask.isPending,
                    )}
                  </li>
                ))}
              </ul>
            )}
            {detail.hidden_count > 0 ? (
              <p className="text-muted-foreground text-sm">
                {t("work.goals.hidden", { count: detail.hidden_count })}
              </p>
            ) : null}
          </>
        )}
      </CardContent>
      <ConfirmDialog
        open={deleting}
        title={t("work.goals.confirm.delete_title")}
        description={t("work.goals.confirm.delete_text")}
        confirmLabel={t("work.goals.confirm.delete_action")}
        variant="destructive"
        isPending={remove.isPending}
        onConfirm={() =>
          remove.mutate(goal.uuid, { onSettled: () => setDeleting(false) })
        }
        onCancel={() => setDeleting(false)}
      />
    </Card>
  );
}

/** Picks a project, then a task or a milestone of it to link. */
function GoalLinker({ goal }: { goal: WorkGoal }) {
  const { t } = useLocale();
  const slug = useActiveOrganization().active?.slug ?? "";
  const projects = useProjectsList({ limit: 100, offset: 0 }).data?.items ?? [];
  const [picked, setPicked] = useState("");
  const project = goal.project?.uuid ?? picked;
  const linkTask = useLinkGoalTask();
  const linkMilestone = useLinkGoalMilestone();
  const searchTasks = useCallback(
    async (q: string) => {
      if (!project) return [];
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
    <div className="grid gap-2 md:grid-cols-3">
      {goal.project ? null : (
        <Select value={picked} onValueChange={setPicked}>
          <SelectTrigger
            className="w-full"
            aria-label={t("work.goals.pick_project")}
          >
            <SelectValue placeholder={t("work.goals.pick_project")} />
          </SelectTrigger>
          <SelectContent>
            {projects.map((p) => (
              <SelectItem key={p.uuid} value={p.uuid}>
                {p.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
      {project ? (
        <>
          <AsyncCombobox
            key={project}
            value=""
            onValueChange={(item) => {
              if (item) {
                linkTask.mutate({ goal: goal.uuid, item, linked: true });
              }
            }}
            loadOptions={searchTasks}
            placeholder={t("work.goals.add_task")}
            aria-label={t("work.goals.add_task")}
          />
          <MilestonePicker
            project={project}
            onPick={(item) =>
              linkMilestone.mutate({ goal: goal.uuid, item, linked: true })
            }
          />
        </>
      ) : null}
    </div>
  );
}

function MilestonePicker({
  project,
  onPick,
}: {
  project: string;
  onPick: (uuid: string) => void;
}) {
  const { t } = useLocale();
  const items = useMilestones(project).data?.items ?? [];
  return (
    <Select value="" onValueChange={onPick} disabled={items.length === 0}>
      <SelectTrigger
        className="w-full"
        aria-label={t("work.goals.add_milestone")}
      >
        <SelectValue placeholder={t("work.goals.add_milestone")} />
      </SelectTrigger>
      <SelectContent>
        {items.map((m) => (
          <SelectItem key={m.uuid} value={m.uuid}>
            {m.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
