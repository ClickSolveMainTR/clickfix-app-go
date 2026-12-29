"use client";

import { Copy } from "lucide-react";

import { AppDialog } from "@/components/dialogs/app-dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

function Copyable({ label, value }: { label: string; value: string }) {
  const { t } = useLocale();
  return (
    <div className="space-y-1">
      <p className="text-sm font-medium">{label}</p>
      <div className="flex gap-2">
        <Input readOnly value={value} aria-label={label} />
        <Button
          type="button"
          variant="outline"
          size="icon"
          aria-label={`${t("oncall.monitors.heartbeat.copy")}: ${label}`}
          onClick={async () => {
            await navigator.clipboard.writeText(value);
            appToast.success(t("oncall.monitors.heartbeat.copied"));
          }}
        >
          <Copy className="size-4" />
        </Button>
      </div>
    </div>
  );
}

/** Shows the secret of a heartbeat monitor, which cannot be read again. */
export function HeartbeatSecretDialog({
  uuid,
  secret,
  onClose,
}: {
  uuid: string;
  secret: string;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const url = `${window.location.origin}/api/v1/webhooks/heartbeat/${uuid}`;
  return (
    <AppDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t("oncall.monitors.heartbeat.secret_title")}
      description={t("oncall.monitors.heartbeat.secret_hint")}
      className="sm:max-w-xl"
    >
      <div className="grid gap-4">
        <Copyable
          label={t("oncall.monitors.heartbeat.command")}
          value={`curl -fsS -X POST -H "X-Webhook-Secret: ${secret}" ${url}`}
        />
      </div>
    </AppDialog>
  );
}
