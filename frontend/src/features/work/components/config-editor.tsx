"use client";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfigSetCard } from "@/features/work/components/config-set-card";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import type { WorkConfigScope } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const SETS = [
  ["status", "statuses"],
  ["label", "labels"],
  ["priority", "priorities"],
  ["request_status", "request_statuses"],
  ["request_category", "request_categories"],
] as const;

/** Statuses, labels and priorities (TMS-21) and the sets of requests (TMS-46) of a project, a department or the organization. */
export function ConfigEditor({
  scope,
  readOnly = false,
  departmentName,
  parent,
}: {
  scope: WorkConfigScope;
  /** An archived project. */
  readOnly?: boolean;
  departmentName?: string;
  /** What the scope inherits from; none for the organization. */
  parent?: WorkConfigScope;
}) {
  const { t } = useLocale();
  const query = useWorkConfig(scope);
  const config = query.data;

  if (query.isError && !config) {
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t("work.config.load_failed")}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  if (!config) return <Loading label={t("common.loading")} />;
  return (
    <div className="space-y-4">
      {SETS.map(([kind, field]) => {
        const set = config[field];
        return (
          <ConfigSetCard
            key={`${scope.uuid}-${kind}-${set.source}-${set.version}`}
            scope={scope}
            kind={kind}
            set={set}
            canManage={config.can_manage && !readOnly}
            departmentName={departmentName}
            parent={parent}
          />
        );
      })}
    </div>
  );
}
