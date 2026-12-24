"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import type { UnmatchedItem } from "@/features/work/lib/replacements";
import type {
  WorkConfigReplacement,
  WorkConfigScope,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const NO_SCOPE: WorkConfigScope = { type: "organization", uuid: "" };

/**
 * Asks where the tasks go whose status is not in the new list (TMS-22). The
 * choices are `names`, or the statuses that count for `scope`.
 */
export function ReplacementDialog({
  items,
  names,
  scope,
  isPending,
  onCancel,
  onSubmit,
}: {
  items: UnmatchedItem[];
  names?: string[];
  scope?: WorkConfigScope;
  isPending: boolean;
  onCancel: () => void;
  onSubmit: (replacements: WorkConfigReplacement[]) => void;
}) {
  const { t } = useLocale();
  const config = useWorkConfig(scope ?? NO_SCOPE);
  const options =
    names ?? config.data?.statuses.items.map((item) => item.name) ?? [];
  const [chosen, setChosen] = useState<Record<string, string>>({});

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !isPending) onCancel();
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("work.config.replace.title")}</DialogTitle>
          <DialogDescription>
            {t("work.config.replace.description")}
          </DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          {items.map((item) => (
            <div key={item.uuid} className="space-y-2">
              <Label htmlFor={`replace-${item.uuid}`}>
                {t("work.config.replace.from", { name: item.name })}
              </Label>
              <Select
                value={chosen[item.uuid] ?? ""}
                onValueChange={(name) =>
                  setChosen((prev) => ({ ...prev, [item.uuid]: name }))
                }
              >
                <SelectTrigger id={`replace-${item.uuid}`} className="w-full">
                  <SelectValue
                    placeholder={t("work.config.replace.placeholder")}
                  />
                </SelectTrigger>
                <SelectContent>
                  {options.map((name) => (
                    <SelectItem key={name} value={name}>
                      {name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          ))}
        </div>
        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            disabled={isPending}
            onClick={onCancel}
          >
            {t("form.cancel")}
          </Button>
          <Button
            type="button"
            disabled={isPending || items.some((item) => !chosen[item.uuid])}
            onClick={() =>
              onSubmit(
                items.map(({ uuid }) => ({ uuid, name: chosen[uuid] ?? "" })),
              )
            }
          >
            {t("work.config.replace.submit")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
