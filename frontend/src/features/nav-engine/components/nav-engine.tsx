"use client";

import { Fragment } from "react";

import {
  SidebarContent,
  SidebarGroup,
  SidebarGroupLabel,
  SidebarSeparator,
  useSidebar,
} from "@/components/ui/sidebar";
import { NavGroup } from "@/features/nav-engine/components/nav-group";
import { visibleNavItems } from "@/features/nav-engine/lib/access";
import type { NavCatalog, NavGroupDef } from "@/features/nav-engine/types";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

export function NavEngine({
  catalog,
  homeHref,
}: {
  catalog: NavCatalog;
  homeHref: string;
}) {
  const groups = catalog.groups;
  return (
    <SidebarContent>
      {groups.map((group, index) => {
        const startsSection =
          group.sectionKey !== undefined &&
          groups[index - 1]?.sectionKey !== group.sectionKey;
        return (
          <Fragment key={group.id}>
            {startsSection ? (
              <NavSectionHeading
                labelKey={group.sectionKey!}
                groups={sectionRun(groups, index)}
              />
            ) : null}
            <NavGroup
              group={group}
              catalogId={catalog.id}
              homeHref={homeHref}
            />
          </Fragment>
        );
      })}
    </SidebarContent>
  );
}

/** Consecutive groups from `start` that share its section. */
function sectionRun(groups: NavGroupDef[], start: number) {
  const key = groups[start].sectionKey;
  const run: NavGroupDef[] = [];
  for (let i = start; i < groups.length && groups[i].sectionKey === key; i++) {
    run.push(groups[i]);
  }
  return run;
}

/** Section heading; hidden when no group of the section has a permitted item. */
function NavSectionHeading({
  labelKey,
  groups,
}: {
  labelKey: string;
  groups: NavGroupDef[];
}) {
  const { t } = useLocale();
  const { can, canAny } = usePermission();
  const { isMobile, state } = useSidebar();
  const visible = groups.some(
    (group) => visibleNavItems(group, { can, canAny }).length > 0,
  );
  if (!visible) return null;
  if (!isMobile && state === "collapsed") {
    return <SidebarSeparator className="mx-auto my-1 w-6" />;
  }
  return (
    <SidebarGroup className="pt-3 pb-0">
      <SidebarGroupLabel className="text-sidebar-foreground/50 h-6 text-[11px] tracking-wider uppercase">
        {t(labelKey)}
      </SidebarGroupLabel>
    </SidebarGroup>
  );
}
