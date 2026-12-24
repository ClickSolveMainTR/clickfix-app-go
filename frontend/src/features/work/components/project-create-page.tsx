"use client";

import { useRouter } from "next/navigation";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage } from "@/components/entity";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { ProjectForm } from "@/features/work/components/project-form";
import { useCreateProject } from "@/features/work/hooks/use-projects";
import { formToProjectInput } from "@/features/work/schemas/project-form";
import { useLocale } from "@/providers/locale-provider";

/** `/work/projects/create` (TMS-20). */
export function ProjectCreatePage() {
  const { t } = useLocale();
  const router = useRouter();
  const create = useCreateProject();
  return (
    <EntityPage
      title={t("work.projects.create_title")}
      description={t("work.projects.create_description")}
      // TODO(TMS-14): the API also lets department managers open projects.
      permission={permissions.tenant.work.admin}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.projects.create_forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title"), href: routes.cms.work },
        { label: t("work.projects.create_title") },
      ]}
    >
      <ProjectForm
        onCancel={() => router.push(routes.cms.work)}
        onSubmit={async (values) => {
          const project = await create.mutateAsync(formToProjectInput(values));
          router.replace(routes.cms.workProject(project.uuid));
        }}
      />
    </EntityPage>
  );
}
