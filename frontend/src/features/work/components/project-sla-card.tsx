"use client";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  useProjectSla,
  useSetProjectSla,
} from "@/features/work/hooks/use-projects";
import { useLocale } from "@/providers/locale-provider";

const NONE = "none";

/** The SLA policy that counts for the requests of a project (TMS-52). */
export function ProjectSlaCard({
  project,
  canEdit,
}: {
  project: string;
  canEdit: boolean;
}) {
  const { t } = useLocale();
  const query = useProjectSla(project);
  const set = useSetProjectSla(project);
  const data = query.data;
  const policy = data?.policy ?? null;
  const options = [...(data?.options ?? [])];
  // One that is switched off stays visible while it is the chosen one.
  if (policy && !options.some(({ uuid }) => uuid === policy.uuid)) {
    options.unshift(policy);
  }

  return (
    <EntitySectionCard
      title={t("work.project_sla.title")}
      description={t("work.project_sla.description")}
      contentClassName="space-y-3"
    >
      {!data ? (
        query.isError ? (
          <ErrorState
            className="py-6"
            title={t("work.project_sla.load_failed")}
            onRetry={() => void query.refetch()}
          />
        ) : (
          <Loading label={t("common.loading")} />
        )
      ) : null}
      {data ? (
        <>
          <div className="flex flex-wrap items-center gap-2">
            {canEdit && options.length ? (
              <Select
                value={policy?.uuid ?? NONE}
                disabled={set.isPending}
                onValueChange={(value) =>
                  set.mutate(value === NONE ? null : value)
                }
              >
                <SelectTrigger
                  className="w-full sm:w-72"
                  aria-label={t("work.project_sla.label")}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE}>
                    {t("work.project_sla.none")}
                  </SelectItem>
                  {options.map(({ uuid, name }) => (
                    <SelectItem key={uuid} value={uuid}>
                      {name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : (
              <span className="text-sm">
                {policy?.name ?? t("work.project_sla.none")}
              </span>
            )}
            {policy && !policy.is_active ? (
              <Badge variant="warning">{t("work.project_sla.inactive")}</Badge>
            ) : null}
          </div>
          {!policy?.is_active ? (
            <p className="text-muted-foreground text-sm">
              {t("work.project_sla.none_hint")}
            </p>
          ) : !data.has_hours ? (
            <p className="text-warning text-sm">
              {t("work.project_sla.no_hours")}
            </p>
          ) : null}
          {canEdit && !options.length ? (
            <p className="text-muted-foreground text-sm">
              {t("work.project_sla.no_options")}
            </p>
          ) : null}
        </>
      ) : null}
    </EntitySectionCard>
  );
}
