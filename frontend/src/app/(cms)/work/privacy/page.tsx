"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkPrivacyPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <WorkPrivacyPage />
    </ActiveOrganizationGate>
  );
}
