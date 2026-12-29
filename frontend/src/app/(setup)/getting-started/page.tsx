"use client";

import { Suspense } from "react";

import { SmartSetupPage, SmartSetupSkeleton } from "@/features/onboarding";

/** AI-assisted set-up and template gallery of the active organization (CF-140). */
export default function SmartSetupRoute() {
  return (
    <Suspense fallback={<SmartSetupSkeleton />}>
      <SmartSetupPage />
    </Suspense>
  );
}
