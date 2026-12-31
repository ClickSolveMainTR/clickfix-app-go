"use client";

import {
  BookOpen,
  CalendarDays,
  ChartColumn,
  ClipboardCheck,
  KeyRound,
  ScrollText,
  Settings2,
  ShieldCheck,
  Sunrise,
  Target,
} from "lucide-react";
import Link from "next/link";
import { notFound, useRouter } from "next/navigation";
import { useMemo, useState } from "react";

import { EmptyState } from "@/components/common/empty-state";
import { ErrorState } from "@/components/common/error-state";
import {
  EntityActions,
  EntityCreateButton,
  EntityPage,
  EntityTable,
  EntityToolbar,
  useServerListState,
} from "@/components/entity";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { useDepartmentOptions } from "@/features/departments";
import { BreakGlassBanner } from "@/features/work/components/break-glass-banner";
import { NeedsDepartmentState } from "@/features/work/components/needs-department-state";
import { useProjectsColumns } from "@/features/work/components/projects-columns";
import { WorkExportMenu } from "@/features/work/components/work-export-menu";
import { useMayReadAudit } from "@/features/work/hooks/use-audit";
import { useMorningSummarySettings } from "@/features/work/hooks/use-morning-summary";
import { useProjectsList } from "@/features/work/hooks/use-projects";
import { useWorkOverview } from "@/features/work/hooks/use-work";
import type { ListWorkProjectsParams } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const ALL = "all";

/** Home of the work module: the projects the caller may see (TMS-20). */
export function WorkPage() {
  const { t } = useLocale();
  const router = useRouter();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const [status, setStatus] = useState<"active" | "archived">("active");
  const [department, setDepartment] = useState(ALL);
  const { options: departments } = useDepartmentOptions();
  const archived = status === "archived";

  const listParams = useMemo<ListWorkProjectsParams>(() => {
    const { limit, offset, q } = listState.params;
    return {
      limit,
      offset,
      q,
      department: department === ALL ? undefined : department,
      archived: archived || undefined,
    };
  }, [archived, department, listState.params]);
  const listQuery = useProjectsList(listParams);
  const columns = useProjectsColumns();
  const overview = useWorkOverview();
  const mayReadAudit = useMayReadAudit();
  const morningSummaryOn = useMorningSummarySettings().data?.enabled === true;
  const { can } = usePermission();

  // The API answers 404 when the organization has the module off.
  if (
    listQuery.isError &&
    isApiError(listQuery.error) &&
    listQuery.error.isNotFound
  ) {
    notFound();
  }

  const firstPage = () =>
    listState.setPagination((prev) => ({ ...prev, pageIndex: 0 }));
  const empty =
    listParams.q || listParams.department
      ? "empty_filtered"
      : archived
        ? "empty_archived"
        : "empty";
  // No project at all and no filter: say what to do next instead of an empty
  // table (CF-291). Without a department nobody can open a project, so that
  // comes first; otherwise offer "New project" or say why it is not offered.
  const firstRun =
    empty === "empty" &&
    !listQuery.isLoading &&
    !listQuery.isError &&
    listQuery.data?.total === 0 &&
    !overview.isLoading &&
    !overview.isError;

  return (
    <EntityPage
      title={t("work.page_title")}
      description={t("work.page_description")}
      permission={permissions.tenant.work.access}
      forbiddenFallback={
        <ErrorState
          title={t("common.error_forbidden")}
          description={t("work.forbidden")}
        />
      }
      breadcrumbs={[
        { label: t("layout.breadcrumb_home"), href: routes.cms.home },
        { label: t("work.page_title") },
      ]}
      actions={
        <EntityActions>
          <Button asChild size="sm" variant="outline">
            <Link href={routes.cms.workCalendar}>
              <CalendarDays className="size-4" />
              {t("work.calendar.page_title")}
            </Link>
          </Button>
          <Button asChild size="sm" variant="outline">
            <Link href={routes.cms.workDashboard}>
              <ChartColumn className="size-4" />
              {t("work.dashboard.page_title")}
            </Link>
          </Button>
          <Button asChild size="sm" variant="outline">
            <Link href={routes.cms.workGoals}>
              <Target className="size-4" />
              {t("work.goals.page_title")}
            </Link>
          </Button>
          <Button asChild size="sm" variant="outline">
            <Link href={routes.cms.workPages}>
              <BookOpen className="size-4" />
              {t("work.wiki.page_title")}
            </Link>
          </Button>
          <Button asChild size="sm" variant="outline">
            <Link href={routes.cms.workSettings}>
              <Settings2 className="size-4" />
              {t("work.config.page_title")}
            </Link>
          </Button>
          <Button asChild size="sm" variant="outline">
            <Link href={routes.cms.workAccess}>
              <KeyRound className="size-4" />
              {t("work.access.page_title")}
            </Link>
          </Button>
          <Button asChild size="sm" variant="outline">
            <Link href={routes.cms.workApprovals}>
              <ClipboardCheck className="size-4" />
              {t("work.approvals.page_title")}
            </Link>
          </Button>
          {morningSummaryOn ? (
            <Button asChild size="sm" variant="outline">
              <Link href={routes.cms.workMorningSummary}>
                <Sunrise className="size-4" />
                {t("work.morning_summary.page_title")}
              </Link>
            </Button>
          ) : null}
          {mayReadAudit ? (
            <Button asChild size="sm" variant="outline">
              <Link href={routes.cms.workAudit}>
                <ScrollText className="size-4" />
                {t("work.audit.page_title")}
              </Link>
            </Button>
          ) : null}
          {can(permissions.tenant.work.admin) ? (
            <Button asChild size="sm" variant="outline">
              <Link href={routes.cms.workPrivacy}>
                <ShieldCheck className="size-4" />
                {t("work.privacy.page_title")}
              </Link>
            </Button>
          ) : null}
          {overview.data?.can_create_projects ? (
            <EntityCreateButton
              onClick={() => router.push(routes.cms.workProjectCreate)}
              label={t("work.projects.actions.create")}
            />
          ) : null}
        </EntityActions>
      }
    >
      <BreakGlassBanner />
      {firstRun && overview.data?.needs_department ? (
        <NeedsDepartmentState />
      ) : firstRun ? (
        <EmptyState
          title={t("work.projects.empty_title")}
          description={t(
            overview.data?.can_create_projects
              ? "work.projects.empty_can_create"
              : overview.data?.can_manage_roles
                ? "work.projects.create_needs_role"
                : "work.projects.empty_cannot_create",
          )}
          action={
            overview.data?.can_create_projects ? (
              <EntityCreateButton
                onClick={() => router.push(routes.cms.workProjectCreate)}
                label={t("work.projects.actions.create")}
              />
            ) : overview.data?.can_manage_roles ? (
              <Button variant="outline" asChild>
                <Link href={`${routes.cms.workAccess}?tab=roles`}>
                  {t("work.access.tabs.roles")}
                </Link>
              </Button>
            ) : undefined
          }
        />
      ) : (
        <EntityTable
          columns={columns}
          data={listQuery.data?.items ?? []}
          getRowId={(row) => row.uuid}
          onRowClick={(row) => router.push(routes.cms.workProject(row.uuid))}
          isLoading={listQuery.isLoading}
          isError={listQuery.isError}
          errorDescription={t("work.projects.load_failed")}
          onRetry={() => void listQuery.refetch()}
          emptyTitle={t(`work.projects.${empty}_title`)}
          emptyDescription={t(`work.projects.${empty}_description`)}
          total={listQuery.data?.total ?? 0}
          state={listState.tableState}
          features={{
            persistKey: "tenant-work-projects-v1",
            viewMode: true,
            columnFilters: false,
            rowSelection: false,
          }}
          toolbarExtra={
            <>
              <Select
                value={status}
                onValueChange={(next) => {
                  setStatus(next as "active" | "archived");
                  firstPage();
                }}
              >
                <SelectTrigger
                  className="h-8 w-auto"
                  aria-label={t("work.projects.filter.status")}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="active">
                    {t("work.projects.filter.active")}
                  </SelectItem>
                  <SelectItem value="archived">
                    {t("work.projects.filter.archived")}
                  </SelectItem>
                </SelectContent>
              </Select>
              {departments.length ? (
                <Select
                  value={department}
                  onValueChange={(next) => {
                    setDepartment(next);
                    firstPage();
                  }}
                >
                  <SelectTrigger
                    className="h-8 w-auto"
                    aria-label={t("work.projects.columns.owner_department")}
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={ALL}>
                      {t("work.projects.filter.all_departments")}
                    </SelectItem>
                    {departments.map((option) => (
                      <SelectItem key={option.value} value={option.value}>
                        {option.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              ) : null}
              <WorkExportMenu
                path="/v1/work/projects/export"
                query={{
                  q: listParams.q,
                  department: listParams.department,
                  archived: archived ? "true" : undefined,
                }}
                total={listQuery.data?.total}
              />
              <EntityToolbar
                onRefresh={() => void listQuery.refetch()}
                refreshDisabled={listQuery.isFetching}
              />
            </>
          }
        />
      )}
    </EntityPage>
  );
}
