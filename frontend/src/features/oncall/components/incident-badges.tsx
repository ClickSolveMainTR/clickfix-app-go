"use client";

import { useMemo } from "react";

import { StatusChip } from "@/components/common/status-chip";
import { Badge } from "@/components/ui/badge";
import { useLocale } from "@/providers/locale-provider";

import type { StatusIncident } from "../services/oncall.service";

const STATUS_TONES = {
  scheduled: "default",
  investigating: "danger",
  identified: "warning",
  monitoring: "warning",
  resolved: "success",
} as const;
const SEVERITIES = [
  "degraded",
  "partial_outage",
  "major_outage",
  "maintenance",
];

/** Labels of the API's incident codes; an unknown code is shown as it is. */
export function useIncidentLabels() {
  const { t } = useLocale();
  return useMemo(
    () => ({
      status: (code?: string) =>
        code && code in STATUS_TONES
          ? t(`oncall.incidents.status.${code}`)
          : (code ?? "—"),
      severity: (code: string) =>
        SEVERITIES.includes(code)
          ? t(`oncall.incidents.severity.${code}`)
          : code,
    }),
    [t],
  );
}

/**
 * State of one incident, shown the same way on the on-call alerts tab, the
 * agents' incidents page and the mobile app: "Resolved" once it is over,
 * the incident's own status while it is going on.
 */
export function IncidentStatusChip({ incident }: { incident: StatusIncident }) {
  const { t } = useLocale();
  const labels = useIncidentLabels();
  if (incident.resolved_at)
    return (
      <StatusChip label={t("oncall.incidents.state_resolved")} tone="success" />
    );
  return (
    <StatusChip
      label={labels.status(incident.status)}
      tone={
        STATUS_TONES[incident.status as keyof typeof STATUS_TONES] ?? "danger"
      }
    />
  );
}

export function IncidentSeverityBadge({
  incident,
}: {
  incident: StatusIncident;
}) {
  const labels = useIncidentLabels();
  if (!incident.severity) return null;
  return <Badge variant="outline">{labels.severity(incident.severity)}</Badge>;
}

/** "Public" when the incident is on the status page, "Private" when not. */
export function IncidentVisibilityBadge({
  incident,
}: {
  incident: StatusIncident;
}) {
  const { t } = useLocale();
  return (
    <Badge variant={incident.public ? "secondary" : "outline"}>
      {incident.public
        ? t("oncall.incidents.public")
        : t("oncall.incidents.private")}
    </Badge>
  );
}
