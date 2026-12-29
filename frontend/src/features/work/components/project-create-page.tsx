"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { EntityPage } from "@/components/entity";
import { Button } from "@/components/ui/button";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { NeedsDepartmentState } from "@/features/work/components/needs-department-state";
import { ProjectForm } from "@/features/work/components/project-form";
import { useCreateProject } from "@/features/work/hooks/use-projects";
import { useWorkOverview } from "@/features/work/hooks/use-work";
import { formToProjectInput } from "@/features/work/schemas/project-form";
import { useLocale } from "@/providers/locale-provider";

/** `/work/projects/create` (TMS-20). */
export function ProjectCreatePage() {
  const { t } = useLocale();
  const router = useRouter();
  const create = useCreateProject();
  const overview = useWorkOverview();
  return (
    <EntityPage
      title={t("work.projects.create_title")}
      description={t("work.projects.create_description")}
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
        { label: t("work.projects.create_title") },
      ]}
    >
      {overview.isLoading ? (
        <Loading label={t("common.loading")} />
      ) : overview.isError ? (
        <ErrorState
          title={t("common.error_generic")}
          onRetry={() => void overview.refetch()}
          retryLabel={t("common.retry")}
        />
      ) : overview.data?.needs_department ? (
        <NeedsDepartmentState />
      ) : overview.data?.can_create_projects ? (
        <ProjectForm
          onCancel={() => router.push(routes.cms.work)}
          onSubmit={async (values) => {
            const project = await create.mutateAsync(
              formToProjectInput(values),
            );
            router.replace(routes.cms.workProject(project.uuid));
          }}
        />
      ) : (
        <ErrorState
          title={t("common.error_forbidden")}
          description={t(
            overview.data?.can_manage_roles
              ? "work.projects.create_needs_role"
              : "work.projects.create_forbidden",
          )}
          action={
            overview.data?.can_manage_roles ? (
              <Button variant="outline" asChild>
                <Link href={`${routes.cms.workAccess}?tab=roles`}>
                  {t("work.access.tabs.roles")}
                </Link>
              </Button>
            ) : undefined
          }
        />
      )}
    </EntityPage>
  );
}
