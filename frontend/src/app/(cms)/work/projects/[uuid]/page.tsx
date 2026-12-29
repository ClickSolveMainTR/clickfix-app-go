"use client";

import { useParams } from "next/navigation";

import { ActiveOrganizationGate } from "@/features/tenant";
import { ProjectDetailPage } from "@/features/work";

export default function Page() {
  const params = useParams<{ uuid: string }>();
  return (
    <ActiveOrganizationGate>
      <ProjectDetailPage uuid={params.uuid} />
    </ActiveOrganizationGate>
  );
}
