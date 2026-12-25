"use client";

import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";

import { PermissionGuard } from "@/components/common/permission-guard";
import { Button } from "@/components/ui/button";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { useLocale } from "@/providers/locale-provider";
import { cn } from "@/lib/utils";

export type EntityRowAction = {
  id: string;
  label: string;
  icon?: LucideIcon;
  permission?: string | string[];
  variant?: "default" | "destructive";
  disabled?: boolean;
  /**
   * Why the action is disabled. Shown as the tooltip; the button then stays
   * focusable (aria-disabled) so pointer and keyboard users can read it.
   */
  disabledReason?: string;
  separatorBefore?: boolean;
  onSelect: () => void;
};

type EntityRowActionsProps = {
  actions: EntityRowAction[];
  label?: string;
};

function ActionIconButton({ action }: { action: EntityRowAction }) {
  const Icon = action.icon;
  const blocked = Boolean(action.disabled && action.disabledReason);

  const button = (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className={cn(
            "size-8 shrink-0",
            action.variant === "destructive" &&
              "text-destructive hover:bg-destructive/10 hover:text-destructive",
            blocked && "cursor-not-allowed opacity-50 hover:bg-transparent",
          )}
          disabled={action.disabled && !action.disabledReason}
          aria-disabled={blocked || undefined}
          aria-label={
            blocked ? `${action.label}: ${action.disabledReason}` : action.label
          }
          onClick={() => {
            if (!blocked) action.onSelect();
          }}
        >
          {Icon ? <Icon className="size-4" /> : action.label}
        </Button>
      </TooltipTrigger>
      <TooltipContent side="top" className={cn(blocked && "max-w-64")}>
        {blocked ? action.disabledReason : action.label}
      </TooltipContent>
    </Tooltip>
  );

  if (!action.permission) return button;

  return (
    <PermissionGuard permission={action.permission}>{button}</PermissionGuard>
  );
}

/**
 * Inline icon row actions with tooltips for entity tables.
 */
export function EntityRowActions({ actions, label }: EntityRowActionsProps) {
  const { t } = useLocale();
  const visible = actions.filter(Boolean);
  if (!visible.length) return null;

  return (
    <div
      className="flex items-center justify-end gap-0.5 whitespace-nowrap"
      role="group"
      aria-label={label ?? t("common.actions")}
    >
      {visible.map((action) => (
        <ActionIconButton key={action.id} action={action} />
      ))}
    </div>
  );
}

export type EntityRowActionsRender = (node: ReactNode) => ReactNode;
