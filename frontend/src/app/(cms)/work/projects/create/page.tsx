"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { ProjectCreatePage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <ProjectCreatePage />
    </ActiveOrganizationGate>
  );
}
