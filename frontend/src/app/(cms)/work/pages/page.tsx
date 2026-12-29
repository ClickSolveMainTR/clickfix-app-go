"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkPagesPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <WorkPagesPage />
    </ActiveOrganizationGate>
  );
}
