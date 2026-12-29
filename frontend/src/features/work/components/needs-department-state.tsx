"use client";

import { Building2 } from "lucide-react";
import Link from "next/link";

import { EmptyState } from "@/components/common/empty-state";
import { Button } from "@/components/ui/button";
import { routes } from "@/config/routes";
import { useLocale } from "@/providers/locale-provider";

/**
 * Projects always belong to a department, so an organization without one
 * cannot open any project, whatever roles people hold (CF-291). This state
 * says so and leads to Team > Departments instead of the role screen.
 */
export function NeedsDepartmentState({ className }: { className?: string }) {
  const { t } = useLocale();
  return (
    <EmptyState
      className={className}
      icon={<Building2 className="text-signal size-5" />}
      title={t("work.projects.needs_department_title")}
      description={t("work.projects.needs_department_description")}
      action={
        <Button asChild>
          <Link href={routes.cms.departments.root}>
            {t("work.projects.needs_department_action")}
          </Link>
        </Button>
      }
    />
  );
}
