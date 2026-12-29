"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkSettingsPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <WorkSettingsPage />
    </ActiveOrganizationGate>
  );
}
