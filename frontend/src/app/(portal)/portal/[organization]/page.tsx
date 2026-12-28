import { PortalRequestsPage } from "@/features/work";

export default async function Page({
  searchParams,
}: {
  searchParams: Promise<{ project?: string | string[] }>;
}) {
  const { project } = await searchParams;
  return (
    <PortalRequestsPage
      project={typeof project === "string" ? project : undefined}
    />
  );
}
