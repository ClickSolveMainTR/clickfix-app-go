"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkAccessPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <WorkAccessPage />
    </ActiveOrganizationGate>
  );
}
