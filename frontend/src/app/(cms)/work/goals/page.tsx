"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { GoalsPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <GoalsPage />
    </ActiveOrganizationGate>
  );
}
