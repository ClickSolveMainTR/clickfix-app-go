"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkMorningSummaryPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <WorkMorningSummaryPage />
    </ActiveOrganizationGate>
  );
}
