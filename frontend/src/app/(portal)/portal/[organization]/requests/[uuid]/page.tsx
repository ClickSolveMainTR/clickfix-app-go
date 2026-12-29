import { PortalRequestPage } from "@/features/work";

export default async function Page({
  params,
}: {
  params: Promise<{ uuid: string }>;
}) {
  const { uuid } = await params;
  return <PortalRequestPage key={uuid} uuid={uuid} />;
}
