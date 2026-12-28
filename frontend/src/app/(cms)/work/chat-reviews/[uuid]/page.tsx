"use client";

import { useParams } from "next/navigation";

import { ActiveOrganizationGate } from "@/features/tenant";
import { WorkChatReviewPage } from "@/features/work";

export default function Page() {
  const params = useParams<{ uuid: string }>();
  return (
    <ActiveOrganizationGate>
      <WorkChatReviewPage key={params.uuid} uuid={params.uuid} />
    </ActiveOrganizationGate>
  );
}
