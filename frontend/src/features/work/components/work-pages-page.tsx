"use client";

import { usePathname, useRouter, useSearchParams } from "next/navigation";

import { ErrorState } from "@/components/common/error-state";
import { EntityPage } from "@/components/entity";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { WikiSpace } from "@/features/work/components/wiki-space";
import { usePageDepartments } from "@/features/work/hooks/use-pages";
import { useLocale } from "@/providers/locale-provider";

const OWN = "own";

/** `/work/pages`: one's own notes and department wikis (`?department=`, TMS-38). */
export function WorkPagesPage() {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const department = useSearchParams().get("department") ?? "";
  const departmentsQuery = usePageDepartments();
  const departments = departmentsQuery.data ?? [];

  return (
    <EntityPage
      title={t("work.wiki.page_title")}
      description={t("work.wiki.page_description")}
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
        { label: t("work.wiki.page_title") },
      ]}
    >
      <div className="space-y-4">
        {departmentsQuery.isError && !departmentsQuery.data ? (
          <ErrorState
            className="py-6"
            title={t("common.error_generic")}
            onRetry={() => void departmentsQuery.refetch()}
          />
        ) : null}
        {departments.length ? (
          <Select
            value={department || OWN}
            onValueChange={(value) =>
              router.replace(
                value === OWN ? pathname : `${pathname}?department=${value}`,
                { scroll: false },
              )
            }
          >
            <SelectTrigger
              className="w-full sm:w-72"
              aria-label={t("work.wiki.space_label")}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={OWN}>{t("work.wiki.own_notes")}</SelectItem>
              {departments.map((one) => (
                <SelectItem key={one.uuid} value={one.uuid}>
                  {t("work.wiki.department_wiki", { name: one.name })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
        <WikiSpace
          key={department}
          space={
            department
              ? { scope: "department", uuid: department }
              : { scope: "personal" }
          }
        />
      </div>
    </EntityPage>
  );
}
