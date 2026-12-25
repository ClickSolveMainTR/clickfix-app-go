import type { ReactNode } from "react";

import { PrivacyNoticeGate } from "@/features/work";

/** Every page of work management asks for the privacy notice first (TMS-82). */
export default function WorkLayout({ children }: { children: ReactNode }) {
  return (
    <>
      {children}
      <PrivacyNoticeGate />
    </>
  );
}
