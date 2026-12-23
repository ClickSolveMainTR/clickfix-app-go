"use client";

import type { ReactNode } from "react";

import type {
  NavItemDef,
  NavVisibilityComponent,
} from "@/features/nav-engine/types";

function NavVisibilityGate({
  Visible,
  children,
}: {
  Visible?: NavVisibilityComponent;
  children: (visible: boolean) => ReactNode;
}) {
  if (!Visible) return children(true);
  return <Visible>{children}</Visible>;
}

/**
 * Resolves each item's runtime `Visible` hook before adornments or rendering,
 * keeping hook calls legal inside wrapper components.
 */
export function NavVisibilityTree({
  items,
  children,
}: {
  items: NavItemDef[];
  children: (visibleItems: NavItemDef[]) => ReactNode;
}) {
  return (
    <NavVisibilityTreeInner items={items} index={0} acc={[]}>
      {children}
    </NavVisibilityTreeInner>
  );
}

function NavVisibilityTreeInner({
  items,
  index,
  acc,
  children,
}: {
  items: NavItemDef[];
  index: number;
  acc: NavItemDef[];
  children: (visibleItems: NavItemDef[]) => ReactNode;
}) {
  if (index >= items.length) return children(acc);

  const item = items[index];
  return (
    <NavVisibilityGate Visible={item.Visible}>
      {(visible) => (
        <NavVisibilityTreeInner
          items={items}
          index={index + 1}
          acc={visible ? [...acc, item] : acc}
        >
          {children}
        </NavVisibilityTreeInner>
      )}
    </NavVisibilityGate>
  );
}
