import type { LucideIcon } from "lucide-react";
import type { ComponentType, ReactNode } from "react";

export type NavBadgeVariant =
  "default" | "secondary" | "success" | "warning" | "danger" | "outline";

export type NavCountBadge = {
  kind: "count";
  value: number;
  variant?: NavBadgeVariant;
  max?: number;
  hiddenWhenZero?: boolean;
};

export type NavLabelBadge = {
  kind: "label";
  text: string;
  variant?: NavBadgeVariant;
};

export type NavDotBadge = {
  kind: "dot";
  variant?: NavBadgeVariant;
};

export type NavCustomBadge = {
  kind: "custom";
  id: string;
  render: () => ReactNode;
};

export type NavBadge =
  NavCountBadge | NavLabelBadge | NavDotBadge | NavCustomBadge;

export type NavInfoRow = {
  label: string;
  value: ReactNode;
  tone?: NavBadgeVariant;
};

export type NavInfo = {
  title?: string;
  description?: string;
  rows?: NavInfoRow[];
  /** Replaces the default title/rows panel when set. */
  render?: () => ReactNode;
};

export type NavAdornment = {
  badges?: NavBadge[];
  info?: NavInfo | null;
};

export type NavAdornmentComponent = ComponentType<{
  children: (adornment: NavAdornment) => ReactNode;
}>;

export type NavVisibilityComponent = ComponentType<{
  children: (visible: boolean) => ReactNode;
}>;

export type NavItemDef = {
  id: string;
  titleKey: string;
  href: string;
  icon: LucideIcon;
  permission?: string | string[];
  anyPermission?: string[];
  soon?: boolean;
  /** Command palette icon key (see resolveSearchIcon). */
  searchIcon?: string;
  /** i18n key of extra search words (space separated) for the palette. */
  keywordsKey?: string;
  /** Static badges merged after the live adornment. */
  badges?: NavBadge[];
  info?: NavInfo;
  Adornment?: NavAdornmentComponent;
  /** Optional runtime visibility gate (e.g. module enabled on org). */
  Visible?: NavVisibilityComponent;
};

export type NavGroupDef = {
  id: string;
  labelKey: string;
  /**
   * i18n key of a section heading shared by consecutive groups (e.g. the
   * settings sub-groups under "Settings"). The engine prints it once above
   * the first of them while any of them has a permitted item.
   */
  sectionKey?: string;
  /** Icon used as the collapsed (icon-mode) accordion trigger. */
  icon?: LucideIcon;
  defaultOpen?: boolean;
  collapsible?: boolean;
  permission?: string | string[];
  anyPermission?: string[];
  items: NavItemDef[];
};

export type ResolvedNavItem = {
  item: NavItemDef;
  adornment: NavAdornment;
};

export type NavCatalog = {
  id: string;
  groups: NavGroupDef[];
};
