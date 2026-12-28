import type { Metadata } from "next";
import type { ReactNode } from "react";

import { PortalFrame } from "@/features/work";

export const metadata: Metadata = {
  title: "Destek portalı",
  robots: { index: false, follow: false },
  referrer: "no-referrer",
};

export default async function PortalLayout({
  children,
  params,
}: {
  children: ReactNode;
  params: Promise<{ organization: string }>;
}) {
  const { organization } = await params;
  return <PortalFrame organization={organization}>{children}</PortalFrame>;
}
