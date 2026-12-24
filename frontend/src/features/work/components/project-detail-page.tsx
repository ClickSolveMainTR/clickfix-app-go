"use client";

import { Archive, ArchiveRestore } from "lucide-react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntityActions, EntityPage } from "@/components/entity";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { ConfigEditor } from "@/features/work/components/config-editor";
import { ProjectCustomersTab } from "@/features/work/components/project-customers-tab";
import { ProjectEnvironmentsTab } from "@/features/work/components/project-environments-tab";
import { ProjectForm } from "@/features/work/components/project-form";
import { ProjectMembersTab } from "@/features/work/components/project-members-tab";
import {
  useArchiveProject,
  useProject,
  useUpdateProject,
} from "@/features/work/hooks/use-projects";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";

const TABS = [
  "general",
  "members",
  "customers",
  "config",
  "environments",
] as const;

/** `/work/projects/{uuid}`: Genel, Üyeler, Müşteriler, Görev ayarları and Ortamlar tabs (`?tab=`, TMS-20). */
export function ProjectDetailPage({ uuid }: { uuid: string }) {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const param = useSearchParams().get("tab");
  const query = useProject(uuid);
  const update = useUpdateProject(uuid);
  const archive = useArchiveProject(uuid);
  const [confirmArchive, setConfirmArchive] = useState(false);
  // Access may end while the page is open: do not keep showing the project.
  const notFound = isApiError(query.error) && query.error.isNotFound;
  const project = notFound ? undefined : query.data;
  // Customers are shown to project managers only, as in the API.
  const tabs = TABS.filter(
    (value) => value !== "customers" || project?.can_manage,
  );
  const tab = tabs.find((value) => value === param) ?? "general";
  const archived = Boolean(project?.archived_at);
  // Archived projects are read-only.
  const canManage = Boolean(project?.can_manage) && !archived;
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
        project?.can_manage ? (
          <EntityActions>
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
          </EntityActions>
        ) : null
      }
    >
      {query.isLoading ? <Loading label={t("common.loading")} /> : null}
      {query.isError && !project ? (
        <ErrorState
          title={t("common.error_generic")}
          description={
            notFound
              ? t("work.projects.not_found")
              : t("work.projects.load_one_failed")
          }
          onRetry={() => void query.refetch()}
          retryLabel={t("common.retry")}
        />
      ) : null}
      {project ? (
        <>
          {archived ? (
            <Alert className="mb-4">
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
                next === "general" ? pathname : `${pathname}?tab=${next}`,
                { scroll: false },
              )
            }
            className="space-y-4"
          >
            <TabsList>
              {tabs.map((value) => (
                <TabsTrigger key={value} value={value}>
                  {t(`work.projects.tabs.${value}`)}
                </TabsTrigger>
              ))}
            </TabsList>
            <TabsContent value="general">
              <ProjectForm
                key={project.version}
                project={project}
                disabled={!canManage}
                onSubmit={(values) => update.mutateAsync({ project, values })}
              />
            </TabsContent>
            <TabsContent value="members">
              <ProjectMembersTab project={project} canManage={canManage} />
            </TabsContent>
            {project.can_manage ? (
              <TabsContent value="customers">
                <ProjectCustomersTab project={project} canManage={canManage} />
              </TabsContent>
            ) : null}
            <TabsContent value="config">
              <ConfigEditor
                scope={{ type: "project", uuid: project.uuid }}
                readOnly={archived}
                departmentName={project.owner_department.name}
              />
            </TabsContent>
            <TabsContent value="environments">
              <ProjectEnvironmentsTab project={project} canManage={canManage} />
            </TabsContent>
          </Tabs>
        </>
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
