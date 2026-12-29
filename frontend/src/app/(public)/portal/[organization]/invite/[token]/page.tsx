import type { Metadata } from "next";

import { PortalInvitationPage } from "@/features/work";

// The address holds the invitation's token.
export const metadata: Metadata = {
  robots: { index: false, follow: false },
  referrer: "no-referrer",
};

export default async function Page({
  params,
}: {
  params: Promise<{ organization: string; token: string }>;
}) {
  const { organization, token } = await params;
  return <PortalInvitationPage organization={organization} token={token} />;
}
