"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkApprovalsPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <WorkApprovalsPage />
    </ActiveOrganizationGate>
  );
}
