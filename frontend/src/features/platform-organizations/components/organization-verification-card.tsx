"use client";

import { useState } from "react";

import { StatusChip } from "@/components/common/status-chip";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { Button } from "@/components/ui/button";
import { permissions } from "@/config/permissions";
import { ownerLabel } from "@/features/platform-organizations/components/organization-cells";
import { useSetOrganizationVerification } from "@/features/platform-organizations/hooks/use-organizations";
import type { OrganizationSummary } from "@/features/platform-organizations/types";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

/**
 * "Doğrulanmış işletme" (CF-276): only a platform admin sets or clears the
 * mark; the remote support app shows the verified badge only when it is on.
 */
export function OrganizationVerificationCard({
  org,
}: {
  org: OrganizationSummary;
}) {
  const { t, locale } = useLocale();
  const { can } = usePermission();
  const canWrite = can(permissions.organizations.write);
  const setVerification = useSetOrganizationVerification();
  const [confirm, setConfirm] = useState(false);
  const verifying = !org.verified;

  return (
    <EntitySectionCard
      title={t("organizations.verification.title")}
      description={t("organizations.verification.description")}
    >
      <div className="flex flex-col gap-3 rounded-lg border p-4 sm:flex-row sm:items-center sm:justify-between">
        <div className="space-y-1.5">
          <StatusChip
            label={
              org.verified
                ? t("organizations.verification.verified")
                : t("organizations.verification.unverified")
            }
            tone={org.verified ? "success" : "default"}
          />
          <p className="text-muted-foreground text-sm">
            {org.verified && org.verified_at
              ? org.verified_by
                ? t("organizations.verification.verified_by", {
                    date: datetime(org.verified_at, undefined, locale),
                    name: ownerLabel(org.verified_by),
                  })
                : t("organizations.verification.verified_at", {
                    date: datetime(org.verified_at, undefined, locale),
                  })
              : t("organizations.verification.unverified_hint")}
          </p>
        </div>
        {canWrite ? (
          <Button
            type="button"
            size="sm"
            variant={verifying ? "default" : "outline"}
            onClick={() => setConfirm(true)}
          >
            {verifying
              ? t("organizations.verification.verify")
              : t("organizations.verification.unverify")}
          </Button>
        ) : null}
      </div>

      <ConfirmDialog
        open={confirm}
        title={
          verifying
            ? t("organizations.verification.verify_title", { name: org.name })
            : t("organizations.verification.unverify_title", {
                name: org.name,
              })
        }
        description={
          verifying
            ? t("organizations.verification.verify_description")
            : t("organizations.verification.unverify_description")
        }
        confirmLabel={
          verifying
            ? t("organizations.verification.verify")
            : t("organizations.verification.unverify")
        }
        variant={verifying ? "default" : "destructive"}
        isPending={setVerification.isPending}
        onCancel={() => setConfirm(false)}
        onConfirm={() =>
          setVerification.mutate(
            { uuid: org.uuid, verified: verifying },
            { onSettled: () => setConfirm(false) },
          )
        }
      />
    </EntitySectionCard>
  );
}
