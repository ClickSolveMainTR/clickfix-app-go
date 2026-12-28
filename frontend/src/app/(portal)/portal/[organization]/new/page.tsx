import { redirect } from "next/navigation";

import { routes } from "@/config/routes";
import { PortalCreatePage } from "@/features/work";

export default async function Page({
  params,
  searchParams,
}: {
  params: Promise<{ organization: string }>;
  searchParams: Promise<{ project?: string | string[] }>;
}) {
  const { organization } = await params;
  const { project } = await searchParams;
  if (typeof project !== "string") redirect(routes.portal.home(organization));
  return <PortalCreatePage project={project} />;
}
