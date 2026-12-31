"use client";

import Link from "next/link";
import { Archive, Building2, Trash2, MessagesSquare } from "lucide-react";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import {
  EntityActions,
  EntityPage,
  EntitySectionCard,
} from "@/components/entity";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { TaskSummary } from "@/features/work/components/ai-summary";
import { TaskCodeModuleCard } from "@/features/work/components/code-module-select";
import { TaskActivity } from "@/features/work/components/task-activity";
import { TaskAttachmentsCard } from "@/features/work/components/task-attachments-card";
import { TaskComments } from "@/features/work/components/task-comments";
import { TaskDependenciesCard } from "@/features/work/components/task-dependencies-card";
import { TaskDispatchesCard } from "@/features/work/components/task-dispatches-card";
import { TaskRequestsCard } from "@/features/work/components/task-requests-card";
import { TaskPreAnalysesCard } from "@/features/work/components/pre-analysis";
import { TaskFieldsCard } from "@/features/work/components/task-fields-card";
import { TaskSubtasksCard } from "@/features/work/components/task-subtasks-card";
import { TASK_LINK } from "@/features/work/components/task-markdown";
import { TaskGitCard } from "@/features/work/components/task-git-card";
import { TaskTextCard } from "@/features/work/components/task-text-card";
import { TaskTimePanel } from "@/features/work/components/task-time-panel";
import { useProject } from "@/features/work/hooks/use-projects";
import { useTaskLive } from "@/features/work/hooks/use-task-live";
import { useTask, useTaskMutation } from "@/features/work/hooks/use-tasks";
import { tasksService } from "@/features/work/services/tasks.service";
import type { WorkTaskDetail } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

function TaskBody({ task }: { task: WorkTaskDetail }) {
  const { t } = useLocale();
  // A department the task is dispatched to does not see the project.
  const project = useProject(task.via_dispatch ? "" : task.project.uuid).data;
  const archived = Boolean(project?.archived_at);
  return (
    <>
      {archived ? (
        <Alert>
          <Archive />
          <AlertDescription>
            {t("work.projects.archived_notice")}
          </AlertDescription>
        </Alert>
      ) : null}
      {task.via_dispatch ? (
        <Alert>
          <Building2 />
          <AlertDescription>
            {t("work.tasks.via_dispatch_notice")}
          </AlertDescription>
        </Alert>
      ) : null}
      <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <div className="flex min-w-0 flex-col gap-4">
          <TaskTextCard task={task} />
          <TaskRequestsCard task={task.uuid} />
          <TaskPreAnalysesCard task={task.uuid} />
          <TaskGitCard task={task.uuid} />
          {task.source ? (
            <Link
              href={`${
                task.source.kind === "channel"
                  ? `${routes.cms.workChannels}?channel=`
                  : `${routes.cms.teamChat}?thread=`
              }${task.source.thread_uuid}`}
              className={`${TASK_LINK} flex items-center gap-1.5 text-sm`}
            >
              <MessagesSquare className="size-4 shrink-0" />
              {t("work.chat_task.source", {
                title: task.source.title || t("layout.nav_team_chat"),
              })}
            </Link>
          ) : null}
          {task.via_dispatch ? null : (
            <>
              <TaskSubtasksCard task={task} project={project} />
              <TaskDependenciesCard task={task} />
            </>
          )}
          <TaskAttachmentsCard task={task} />
          {task.via_dispatch ? null : (
            <EntitySectionCard title={t("work.time.task_title")}>
              <TaskTimePanel task={task.uuid} />
            </EntitySectionCard>
          )}
          <EntitySectionCard
            title={t("work.tasks.stream_title")}
            contentClassName="space-y-4"
          >
            {task.via_dispatch ? null : (
              <TaskSummary task={task.uuid} project={task.project.uuid} />
            )}
            <Tabs defaultValue="comments" className="space-y-4">
              <TabsList>
                <TabsTrigger value="comments">
                  {t("work.tasks.comments_title")}
                </TabsTrigger>
                <TabsTrigger value="activity">
                  {t("work.tasks.activity_title")}
                </TabsTrigger>
              </TabsList>
              <TabsContent value="comments">
                <TaskComments task={task} readOnly={archived} />
              </TabsContent>
              <TabsContent value="activity">
                <TaskActivity task={task.uuid} />
              </TabsContent>
            </Tabs>
          </EntitySectionCard>
        </div>
        <div className="order-first flex min-w-0 flex-col gap-4 lg:order-none">
          <TaskFieldsCard task={task} project={project} />
          <TaskCodeModuleCard
            task={task.uuid}
            project={task.via_dispatch ? "" : task.project.uuid}
            archived={archived}
          />
          <TaskDispatchesCard task={task} project={project} />
        </div>
      </div>
    </>
  );
}

/** `/work/tasks/{uuid}`: one task with everything on it (TMS-29). */
export function TaskDetailPage({ uuid }: { uuid: string }) {
  const { t } = useLocale();
  const router = useRouter();
  const query = useTask(uuid);
  useTaskLive(
    uuid,
    query.data?.via_dispatch ? undefined : query.data?.project.uuid,
  );
  const [confirmDelete, setConfirmDelete] = useState(false);
  const remove = useTaskMutation((slug, id: string) =>
    tasksService.remove(slug, id),
  );
  // Access may end while the page is open: do not keep showing the task.
  const notFound = isApiError(query.error) && query.error.isNotFound;
  // After deleting it here the page is about to leave.
  const leaving = remove.isPending || remove.isSuccess;
  const task = notFound && !leaving ? undefined : query.data;
  const title = task?.title ?? t("work.tasks.detail_title");

  return (
    <EntityPage
      title={title}
      description={task ? `${task.code} · ${task.project.name}` : undefined}
      permission={permissions.tenant.work.access}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        ...(task
          ? [
              {
                label: task.project.name,
                href: task.via_dispatch
                  ? undefined
                  : routes.cms.workProject(task.project.uuid),
              },
            ]
          : []),
        { label: task?.code ?? title },
      ]}
      actions={
        task?.can_edit ? (
          <EntityActions>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => setConfirmDelete(true)}
            >
              <Trash2 className="size-4" />
              {t("work.tasks.actions.delete")}
            </Button>
          </EntityActions>
        ) : null
      }
    >
      {query.isLoading ? <Loading label={t("common.loading")} /> : null}
      {query.isError && !task ? (
        <ErrorState
          title={t("common.error_generic")}
          description={t(
            notFound ? "work.tasks.not_found" : "work.tasks.load_failed",
          )}
          // Asking again does not bring a missing task back.
          onRetry={notFound ? undefined : () => void query.refetch()}
          retryLabel={t("common.retry")}
        />
      ) : null}
      {task ? <TaskBody task={task} /> : null}
      <ConfirmDialog
        open={confirmDelete}
        title={t("work.tasks.delete_title", { code: task?.code ?? "" })}
        description={t(
          task?.subtasks
            ? "work.tasks.delete_with_subtasks"
            : "work.tasks.delete_description",
        )}
        confirmLabel={t("work.tasks.actions.delete")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setConfirmDelete(false)}
        onConfirm={() => {
          if (!task) return;
          remove.mutate(task.uuid, {
            onSuccess: () => {
              appToast.success(
                t("work.tasks.toast.deleted", { code: task.code }),
              );
              router.replace(routes.cms.workProject(task.project.uuid));
            },
            onError: () => setConfirmDelete(false),
          });
        }}
      />
    </EntityPage>
  );
}
