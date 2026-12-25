"use client";

import { TriangleAlert, UserX } from "lucide-react";
import { useState } from "react";

import { AppDialog } from "@/components/dialogs/app-dialog";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useLocale } from "@/providers/locale-provider";

/** Asks to type the name of the person before their data is erased. */
export function ErasureConfirmDialog({
  name,
  scope,
  pending,
  open,
  onOpenChange,
  onConfirm,
}: {
  name: string;
  /** What is deleted and what stays. */
  scope: React.ReactNode;
  pending: boolean;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** Call `close` once the erasure was accepted. */
  onConfirm: (close: () => void) => void;
}) {
  const { t } = useLocale();
  const [typed, setTyped] = useState("");
  const [ack, setAck] = useState(false);
  const ready = typed.trim() === name.trim() && ack;
  const close = (next: boolean) => {
    if (next && pending) return;
    if (!next) {
      setTyped("");
      setAck(false);
    }
    onOpenChange(next);
  };
  return (
    <AppDialog
      open={open}
      onOpenChange={close}
      title={t("privacy.erase.title")}
      description={t("privacy.erase.description")}
      footer={
        <>
          <Button
            variant="outline"
            onClick={() => close(false)}
            disabled={pending}
          >
            {t("common.cancel")}
          </Button>
          <Button
            variant="destructive"
            disabled={!ready || pending}
            onClick={() => onConfirm(() => close(false))}
          >
            <UserX className="size-4" />
            {t("privacy.erase.confirm")}
          </Button>
        </>
      }
    >
      <div className="space-y-4">
        <Alert variant="destructive">
          <TriangleAlert className="size-4" />
          <AlertTitle>{t("privacy.erase.irreversible")}</AlertTitle>
          <AlertDescription>{scope}</AlertDescription>
        </Alert>
        <div className="space-y-2">
          <Label htmlFor="erase-confirm">
            {t("privacy.erase.type_label", { value: name })}
          </Label>
          <Input
            id="erase-confirm"
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
            autoComplete="off"
            spellCheck={false}
          />
        </div>
        <label className="flex items-start gap-2 text-sm">
          <Checkbox
            checked={ack}
            onCheckedChange={(v) => setAck(v === true)}
            className="mt-0.5"
          />
          <span>{t("privacy.erase.ack")}</span>
        </label>
      </div>
    </AppDialog>
  );
}
