"use client";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkCalendarPage } from "@/features/work";

export default function Page() {
  return (
    <ActiveOrganizationGate>
      <WorkCalendarPage />
    </ActiveOrganizationGate>
  );
}
