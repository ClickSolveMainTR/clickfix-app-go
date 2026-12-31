"use client";

import { useCallback, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { RunningTimer } from "@/features/work/components/running-timer";
import { TaskTimePanel } from "@/features/work/components/task-time-panel";
import { useProjectTime } from "@/features/work/hooks/use-time";
import { formatDuration } from "@/features/work/lib/duration";
import { tasksService } from "@/features/work/services/tasks.service";
import { useLocale } from "@/providers/locale-provider";

/** "Zaman" tab of a project: log time on a task, totals by person and task. */
export function ProjectTimeTab({ project }: { project: string }) {
  const { t } = useLocale();
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const totalsQuery = useProjectTime(project);
  const totals = totalsQuery.data;
  const [task, setTask] = useState("");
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
    <div className="space-y-4">
      <RunningTimer shownTask={task} />
      <Card>
        <CardHeader>
          <CardTitle>{t("work.time.task_title")}</CardTitle>
          <CardDescription>{t("work.time.task_description")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <AsyncCombobox
            value={task}
            onValueChange={setTask}
            loadOptions={searchTasks}
            placeholder={t("work.time.pick_task")}
            aria-label={t("work.time.pick_task")}
          />
          {task ? <TaskTimePanel key={task} task={task} /> : null}
        </CardContent>
      </Card>
      {totals ? (
        <Card>
          <CardHeader>
            <CardTitle>{t("work.time.totals_title")}</CardTitle>
            <CardDescription>
              {t("work.time.total", {
                time: formatDuration(totals.total_seconds),
              })}
            </CardDescription>
          </CardHeader>
          <CardContent
            className={
              totals.total_seconds ? "grid gap-6 md:grid-cols-2" : "hidden"
            }
          >
            <div>
              <h3 className="mb-2 text-sm font-medium">
                {t("work.time.by_user")}
              </h3>
              <ul className="space-y-1 text-sm">
                {totals.by_user.map(({ user, seconds }) => (
                  <li key={user.uuid} className="flex justify-between gap-2">
                    <span>
                      {user.name} {user.surname}
                    </span>
                    <span className="tabular-nums">
                      {formatDuration(seconds)}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
            <div>
              <h3 className="mb-2 text-sm font-medium">
                {t("work.time.by_task")}
              </h3>
              <ul className="space-y-1 text-sm">
                {totals.by_task.map(({ task: item, seconds }) => (
                  <li key={item.uuid} className="flex justify-between gap-2">
                    <Button
                      type="button"
                      variant="link"
                      className="h-auto min-w-0 justify-start p-0"
                      onClick={() => setTask(item.uuid)}
                    >
                      <span className="truncate">
                        {item.code} {item.title}
                      </span>
                    </Button>
                    <span className="tabular-nums">
                      {formatDuration(seconds)}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          </CardContent>
        </Card>
      ) : totalsQuery.isError ? (
        <ErrorState
          className="py-6"
          title={t("common.error_generic")}
          onRetry={() => void totalsQuery.refetch()}
        />
      ) : (
        <Loading label={t("common.loading")} />
      )}
    </div>
  );
}
