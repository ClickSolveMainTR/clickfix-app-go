"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkAuditPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <WorkAuditPage />
    </ActiveOrganizationGate>
  );
}
