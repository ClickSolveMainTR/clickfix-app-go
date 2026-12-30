"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkDashboardPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <WorkDashboardPage />
    </ActiveOrganizationGate>
  );
}
