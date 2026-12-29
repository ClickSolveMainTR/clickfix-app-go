"use client";

import { Briefcase, MessagesSquare } from "lucide-react";

import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { createNavVisibility, defineNavItem } from "@/features/nav-engine";
import { useWorkOverview } from "@/features/work/hooks/use-work";

function useWorkNavVisible() {
  const query = useWorkOverview();
  return query.isSuccess;
}

export const WorkNavVisibility = createNavVisibility(useWorkNavVisible);

export const workNavItem = defineNavItem({
  id: "work",
  titleKey: "layout.nav_work",
  href: routes.cms.work,
  icon: Briefcase,
  permission: permissions.tenant.work.access,
  Visible: WorkNavVisibility,
});

export const workChannelsNavItem = defineNavItem({
  id: "work-channels",
  titleKey: "layout.nav_work_channels",
  href: routes.cms.workChannels,
  icon: MessagesSquare,
  permission: permissions.tenant.work.access,
  Visible: WorkNavVisibility,
});
