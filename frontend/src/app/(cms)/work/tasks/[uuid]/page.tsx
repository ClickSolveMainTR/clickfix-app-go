"use client";

import { useParams } from "next/navigation";

import { ActiveOrganizationGate } from "@/features/tenant";
import { TaskDetailPage } from "@/features/work";

export default function Page() {
  const params = useParams<{ uuid: string }>();
  return (
    <ActiveOrganizationGate>
      <TaskDetailPage key={params.uuid} uuid={params.uuid} />
    </ActiveOrganizationGate>
  );
}
