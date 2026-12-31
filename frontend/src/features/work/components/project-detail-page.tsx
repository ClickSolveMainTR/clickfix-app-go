"use client";

import { useQueryClient } from "@tanstack/react-query";
import { Archive, ArchiveRestore, KeyRound, Plus } from "lucide-react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useEffect, useRef, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntityActions, EntityPage } from "@/components/entity";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { AccessRequestDialog } from "@/features/work/components/access-request-dialogs";
import { AutomationsCard } from "@/features/work/components/automations-card";
import { ConfigEditor } from "@/features/work/components/config-editor";
import { ProjectCustomersTab } from "@/features/work/components/project-customers-tab";
import { ProjectRepositoriesCard } from "@/features/work/components/project-repositories-card";
import { ProjectCodeMapCard } from "@/features/work/components/project-code-map-card";
import { ProjectNightAgentCard } from "@/features/work/components/night-agent";
import { ProjectPreAnalysisCard } from "@/features/work/components/pre-analysis";
import { ProjectEnvironmentsTab } from "@/features/work/components/project-environments-tab";
import { ProjectHealthTab } from "@/features/work/components/project-health-tab";
import { ProjectForm } from "@/features/work/components/project-form";
import { ProjectMembersTab } from "@/features/work/components/project-members-tab";
import { ProjectRequestsTab } from "@/features/work/components/project-requests-tab";
import { ProjectSlaCard } from "@/features/work/components/project-sla-card";
import { RequestTargetsCard } from "@/features/work/components/request-targets-card";
import { WorkCalendarView } from "@/features/work/components/work-calendar-view";
import { ProjectMilestonesTab } from "@/features/work/components/project-milestones-tab";
import { ProjectSprintsTab } from "@/features/work/components/project-sprints-tab";
import { ProjectTasksTab } from "@/features/work/components/project-tasks-tab";
import { ProjectTimeTab } from "@/features/work/components/project-time-tab";
import { TaskCreateDialog } from "@/features/work/components/task-create-dialog";
import { WikiSpace } from "@/features/work/components/wiki-space";
import {
  projectsKeys,
  useArchiveProject,
  useProject,
  useProjectMembers,
  useUpdateProject,
} from "@/features/work/hooks/use-projects";
import { useWorkOverview } from "@/features/work/hooks/use-work";
import { useWorkLive } from "@/features/work/hooks/use-work-live";
import { requestableRoles } from "@/features/work/lib/access-request";
import { isApiError } from "@/lib/api/client";
import { RealtimeChannels } from "@/lib/realtime";
import { useAuth } from "@/providers/auth-provider";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const TABS = [
  "tasks",
  "requests",
  "wiki",
  "general",
  "members",
  "sprints",
  "milestones",
  "calendar",
  "time",
  "customers",
  "config",
  "automations",
  "environments",
  "health",
] as const;

const UUID = /^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i;

/** `/work/projects/{uuid}`: Görevler, Talepler, Wiki, Genel, Üyeler, Müşteriler, Görev ayarları, Otomasyon and Ortamlar tabs (`?tab=`, TMS-20). */
export function ProjectDetailPage({ uuid }: { uuid: string }) {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const param = useSearchParams().get("tab");
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const queryClient = useQueryClient();
  const query = useProject(uuid);
  const update = useUpdateProject(uuid);
  const archive = useArchiveProject(uuid);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const [formDirty, setFormDirty] = useState(false);
  const pendingDetailRefreshRef = useRef(false);
  const [creatingTask, setCreatingTask] = useState(false);
  const [requesting, setRequesting] = useState(false);
  // Access may end while the page is open: do not keep showing the project.
  const notFound = isApiError(query.error) && query.error.isNotFound;
  const project = notFound ? undefined : query.data;
  const { user } = useAuth();
  const { can } = usePermission();
  const overview = useWorkOverview();
  const members = useProjectMembers(project ? uuid : "");
  const own = members.data?.find((member) => member.uuid === user?.uuid);
  // The same for every project the caller cannot see and for none at all; not
  // when the module itself is off.
  const roles = notFound
    ? overview.isSuccess && UUID.test(uuid)
      ? (["viewer", "editor"] as const).slice()
      : []
    : project && members.isSuccess
      ? requestableRoles(project, own)
      : [];
  const requestButton = roles.length ? (
    <Button
      type="button"
      size="sm"
      variant="outline"
      onClick={() => setRequesting(true)}
    >
      <KeyRound className="size-4" />
      {t(own ? "work.approvals.extend" : "work.approvals.ask")}
    </Button>
  ) : null;

  useWorkLive(
    active?.uuid && project
      ? RealtimeChannels.workProject(active.uuid, project.uuid)
      : null,
    formDirty
      ? [
          projectsKeys.members(slug, uuid),
          projectsKeys.customers(slug, uuid),
          [...projectsKeys.all(slug), "list"],
        ]
      : [projectsKeys.detail(slug, uuid), [...projectsKeys.all(slug), "list"]],
    {
      events: ["work.project.changed"],
      onInvalidate: () => {
        if (formDirty) {
          pendingDetailRefreshRef.current = true;
        }
      },
    },
  );

  useEffect(() => {
    if (!formDirty && pendingDetailRefreshRef.current && slug) {
      pendingDetailRefreshRef.current = false;
      void queryClient.invalidateQueries({
        queryKey: projectsKeys.detail(slug, uuid),
      });
    }
  }, [formDirty, queryClient, slug, uuid]);
  // As in the API: customers and automations are for project managers, requests for people
  // with an inbox.
  const canSeeRequests = can(permissions.tenant.conversations.read);
  const tabs = TABS.filter(
    (value) =>
      ((value !== "customers" && value !== "automations") ||
        project?.can_manage) &&
      (value !== "requests" || canSeeRequests),
  );
  const tab = tabs.find((value) => value === param) ?? "tasks";
  const archived = Boolean(project?.archived_at);
  // Archived projects are read-only.
  const canManage = Boolean(project?.can_manage) && !archived;
  // A custom role can give these two without can_manage (TMS-9).
  const canEditSettings = Boolean(project?.can_edit_settings) && !archived;
  const canManageMembers = Boolean(project?.can_manage_members) && !archived;
  const canEdit = Boolean(project?.can_edit) && !archived;
  const title = project?.name ?? t("work.projects.detail_title");

  return (
    <EntityPage
      title={title}
      description={
        project
          ? `${project.key} · ${project.owner_department.name}`
          : t("work.projects.detail_description")
      }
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
        { label: title },
      ]}
      actions={
        project && (canEdit || project.can_manage || requestButton) ? (
          <EntityActions>
            {requestButton}
            {canEdit ? (
              <Button
                type="button"
                size="sm"
                onClick={() => setCreatingTask(true)}
              >
                <Plus className="size-4" />
                {t("work.tasks.actions.create")}
              </Button>
            ) : null}
            {project.can_manage ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={archive.isPending}
                onClick={() =>
                  archived ? archive.mutate(false) : setConfirmArchive(true)
                }
              >
                {archived ? (
                  <ArchiveRestore className="size-4" />
                ) : (
                  <Archive className="size-4" />
                )}
                {archived
                  ? t("work.projects.actions.unarchive")
                  : t("work.projects.actions.archive")}
              </Button>
            ) : null}
          </EntityActions>
        ) : null
      }
    >
      {query.isLoading ? <Loading label={t("common.loading")} /> : null}
      {query.isError && !project ? (
        <ErrorState
          title={t(
            notFound ? "work.projects.not_found" : "common.error_generic",
          )}
          description={
            notFound ? undefined : t("work.projects.load_one_failed")
          }
          onRetry={notFound ? undefined : () => void query.refetch()}
          retryLabel={t("common.retry")}
          action={notFound ? requestButton : null}
        />
      ) : null}
      {project ? (
        <>
          {archived ? (
            <Alert>
              <Archive />
              <AlertDescription>
                {t("work.projects.archived_notice")}
              </AlertDescription>
            </Alert>
          ) : null}
          <Tabs
            value={tab}
            onValueChange={(next) =>
              router.replace(
                next === "tasks" ? pathname : `${pathname}?tab=${next}`,
                { scroll: false },
              )
            }
            className="space-y-4"
          >
            <TabsList className="max-w-full justify-start overflow-x-auto">
              {tabs.map((value) => (
                <TabsTrigger key={value} value={value}>
                  {t(`work.projects.tabs.${value}`)}
                </TabsTrigger>
              ))}
            </TabsList>
            <TabsContent value="tasks">
              <ProjectTasksTab
                project={project}
                canEdit={canEdit}
                canShare={canEditSettings}
              />
            </TabsContent>
            {canSeeRequests ? (
              <TabsContent value="requests">
                <ProjectRequestsTab project={project} canEdit={canEdit} />
              </TabsContent>
            ) : null}
            <TabsContent value="wiki">
              <WikiSpace space={{ scope: "project", uuid: project.uuid }} />
            </TabsContent>
            <TabsContent
              value="general"
              forceMount={formDirty ? true : undefined}
              className="data-[state=inactive]:hidden"
            >
              <ProjectForm
                project={project}
                disabled={!canEditSettings}
                onDirtyChange={setFormDirty}
                onSubmit={(values, replacements) =>
                  update.mutateAsync({ project, values, replacements })
                }
              />
            </TabsContent>
            <TabsContent value="sprints">
              <ProjectSprintsTab project={project.uuid} />
            </TabsContent>
            <TabsContent value="milestones">
              <ProjectMilestonesTab project={project.uuid} />
            </TabsContent>
            <TabsContent value="calendar">
              <WorkCalendarView project={project.uuid} />
            </TabsContent>
            <TabsContent value="time">
              <ProjectTimeTab project={project.uuid} />
            </TabsContent>
            <TabsContent value="members">
              <ProjectMembersTab
                project={project}
                canManage={canManageMembers}
              />
            </TabsContent>
            {project.can_manage ? (
              <TabsContent value="customers">
                <ProjectCustomersTab project={project} canManage={canManage} />
              </TabsContent>
            ) : null}
            <TabsContent value="config" className="space-y-4">
              <ConfigEditor
                scope={{ type: "project", uuid: project.uuid }}
                readOnly={archived}
                departmentName={project.owner_department.name}
                parent={{
                  type: "department",
                  uuid: project.owner_department.uuid,
                }}
              />
              <ProjectSlaCard
                project={project.uuid}
                canEdit={canEditSettings}
              />
              <RequestTargetsCard
                project={project.uuid}
                canEdit={canEditSettings}
              />
            </TabsContent>
            {project.can_manage ? (
              <TabsContent value="automations">
                <AutomationsCard
                  scope={{ type: "project", uuid: project.uuid }}
                  readOnly={archived}
                />
              </TabsContent>
            ) : null}
            <TabsContent value="environments" className="space-y-4">
              {project.can_edit_settings ? (
                <ProjectRepositoriesCard
                  project={project.uuid}
                  readOnly={archived}
                />
              ) : null}
              <ProjectCodeMapCard project={project.uuid} archived={archived} />
              <ProjectPreAnalysisCard
                project={project.uuid}
                archived={archived}
              />
              <ProjectNightAgentCard
                project={project.uuid}
                archived={archived}
              />
              <ProjectEnvironmentsTab
                project={project}
                canManage={canEditSettings}
              />
            </TabsContent>
            <TabsContent value="health" className="space-y-4">
              <ProjectHealthTab
                project={project}
                canEdit={project.can_edit_settings}
                readOnly={archived}
              />
            </TabsContent>
          </Tabs>
        </>
      ) : null}
      {project && creatingTask ? (
        <TaskCreateDialog
          project={project}
          onClose={() => setCreatingTask(false)}
          onCreated={(task) => router.push(routes.cms.workTask(task.uuid))}
        />
      ) : null}
      {requesting && roles.length ? (
        <AccessRequestDialog
          project={uuid}
          roles={roles}
          onClose={() => setRequesting(false)}
          onSent={() => router.push(`${routes.cms.workApprovals}?tab=mine`)}
        />
      ) : null}
      <ConfirmDialog
        open={confirmArchive}
        title={t("work.projects.archive_title", { name: title })}
        description={t("work.projects.archive_description")}
        confirmLabel={t("work.projects.actions.archive")}
        isPending={archive.isPending}
        onCancel={() => setConfirmArchive(false)}
        onConfirm={() =>
          archive.mutate(true, { onSettled: () => setConfirmArchive(false) })
        }
      />
    </EntityPage>
  );
}
