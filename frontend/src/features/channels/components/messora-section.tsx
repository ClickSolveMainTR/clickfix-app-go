"use client";

import { ExternalLink, Loader2, RefreshCw, Unplug, X } from "lucide-react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useEffect, useState, useSyncExternalStore } from "react";

import { BrandLogo } from "@/components/brand-logos";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { ChannelIcon } from "@/features/channels/components/channel-icon";
import {
  campaignHintSeen,
  dismissPitch,
  markCampaignHintSeen,
  pitchDismissed,
  subscribePitch,
} from "@/features/channels/lib/messora-pitch";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  useConnectMessora,
  useMessoraConnections,
  useRefreshMessora,
  useRevokeMessora,
} from "@/features/channels/hooks/use-messora";
import type {
  MessoraConnection,
  MessoraNumber,
} from "@/features/channels/types";
import { localizedHref } from "@/features/landing/lib/locale";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Errors the OAuth callback reports with `?messora_error=<code>`. */
const CALLBACK_ERRORS = new Set([
  "access_denied",
  "invalid_grant",
  "invalid_client",
  "number_in_use",
  "state",
  "session",
  "unavailable",
]);

/** Messora's app; campaigns are sent there (MCF-4). */
const MESSORA_APP_URL = "https://app.messora.tech";

/** Why a connection ended (`disconnect_reason`). */
const REASONS = new Set([
  "disconnected",
  "uninstalled",
  "replaced",
  "plan",
  "unauthorized",
  "revoked",
  "expired",
]);

const STATUS_VARIANT = {
  pending: "warning",
  active: "success",
  disconnected: "danger",
} as const;

/**
 * WhatsApp through Messora (MCF-2). Shown only while the server has the
 * channel turned on (MESSORA_CHANNEL_ENABLED). Connecting sends the person
 * to Messora's consent page; the connection becomes active once Messora's
 * signed test event arrives.
 */
export function MessoraSection({ canManage }: { canManage: boolean }) {
  const { t, locale } = useLocale();
  const query = useMessoraConnections();
  const connect = useConnectMessora();
  const refresh = useRefreshMessora();
  const revoke = useRevokeMessora();
  const [accepted, setAccepted] = useState(false);
  const [revoking, setRevoking] = useState<MessoraConnection | null>(null);
  const org = useActiveOrganization().active?.slug ?? "";
  // The browser's storage: "pending" on the server and before hydration.
  const pitch = useSyncExternalStore(
    subscribePitch,
    () => (org && pitchDismissed(org) ? "hidden" : "shown"),
    () => "pending",
  );
  const [reopened, setReopened] = useState(false);
  useCallbackNotice();

  const data = query.data;
  const connections = data?.connections ?? [];
  const live = connections.filter((c) => c.status !== "disconnected");
  const firstActive = live.find((c) => c.status === "active")?.uuid ?? "";
  // After connecting, the campaign hint shows until it is closed or used
  // (MCF-4).
  const hintSeen = useSyncExternalStore(
    subscribePitch,
    () => !firstActive || campaignHintSeen(firstActive),
    () => true,
  );
  const showHint = canManage && !hintSeen;
  const snoozed = pitch === "hidden" && !reopened;

  if (!data?.enabled) return null;
  // Cross-sell rules (MCF-4): the pitch is for admins only, never while
  // connected, and a dismissal hides it for 90 days.
  if (live.length === 0 && connections.length === 0) {
    if (!canManage || pitch === "pending") return null;
    if (snoozed) {
      // The pitch is hidden; connecting stays one click away.
      return (
        <div className="mb-6 flex items-center justify-between gap-3 rounded-lg border px-4 py-2.5 text-sm">
          <span className="flex items-center gap-2">
            <BrandLogo slug="messora" decorative className="size-4" />
            {t("channels.messora.title")}
          </span>
          <Button variant="outline" size="sm" onClick={() => setReopened(true)}>
            {t("channels.messora.connect")}
          </Button>
        </div>
      );
    }
  }

  return (
    <Card className="mb-6">
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <span className="flex items-center gap-1">
            <BrandLogo slug="messora" decorative className="size-5" />
            <ChannelIcon type="whatsapp" className="size-5" />
          </span>
          {t("channels.messora.title")}
        </CardTitle>
        <CardDescription>
          {live.length === 0
            ? t("channels.messora.pitch")
            : t("channels.messora.description")}
        </CardDescription>
        {canManage && live.length === 0 && connections.length === 0 ? (
          <CardAction>
            <Button
              variant="ghost"
              size="icon"
              className="size-7"
              aria-label={t("channels.messora.pitch_dismiss")}
              title={t("channels.messora.pitch_dismiss")}
              onClick={() => {
                setReopened(false);
                dismissPitch(org);
              }}
            >
              <X className="size-4" />
            </Button>
          </CardAction>
        ) : null}
        {canManage && live.length > 0 ? (
          <CardAction>
            <Button
              variant="outline"
              size="sm"
              disabled={connect.isPending}
              onClick={() => connect.mutate()}
            >
              {t("channels.messora.add_workspace")}
            </Button>
          </CardAction>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-4">
        {showHint ? (
          <Alert>
            <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
              <span>{t("channels.messora.campaign_hint")}</span>
              <span className="flex items-center gap-1">
                <Button asChild size="sm" variant="outline">
                  <a href={MESSORA_APP_URL} target="_blank" rel="noreferrer">
                    {t("channels.messora.open_in_messora")}
                    <ExternalLink className="size-3.5" />
                  </a>
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  className="size-7"
                  aria-label={t("common.close")}
                  onClick={() => markCampaignHintSeen(firstActive)}
                >
                  <X className="size-4" />
                </Button>
              </span>
            </AlertDescription>
          </Alert>
        ) : null}
        {connections.map((c) => (
          <ConnectionRow
            key={c.uuid}
            connection={c}
            canManage={canManage}
            busy={refresh.isPending || revoke.isPending}
            onRefresh={() => refresh.mutate(c.uuid)}
            onRevoke={() => setRevoking(c)}
          />
        ))}

        {canManage && live.length === 0 ? (
          <div className="space-y-3">
            <label className="flex items-start gap-2 text-sm">
              <Checkbox
                checked={accepted}
                onCheckedChange={(v) => setAccepted(v === true)}
                className="mt-0.5"
              />
              <span>
                {t("channels.messora.terms_before")}{" "}
                <Link
                  href={localizedHref("/legal/terms", locale)}
                  target="_blank"
                  className="underline underline-offset-2"
                >
                  {t("channels.messora.terms_link")}
                </Link>{" "}
                {t("channels.messora.terms_after")}
              </span>
            </label>
            <div className="flex flex-wrap items-center gap-3">
              <Button
                disabled={!accepted || connect.isPending}
                onClick={() => connect.mutate()}
              >
                {connect.isPending ? (
                  <Loader2 className="size-4 animate-spin" />
                ) : null}
                {t("channels.messora.connect")}
              </Button>
              <a
                href="https://messora.tech"
                target="_blank"
                rel="noreferrer"
                className="text-muted-foreground text-sm underline underline-offset-2"
              >
                {t("channels.messora.no_account")}
              </a>
            </div>
          </div>
        ) : null}
      </CardContent>

      <ConfirmDialog
        open={revoking !== null}
        variant="destructive"
        title={t("channels.messora.revoke.title", {
          name: revoking?.workspace.name ?? "",
        })}
        description={t("channels.messora.revoke.description")}
        confirmLabel={t("channels.actions.disconnect")}
        isPending={revoke.isPending}
        onCancel={() => setRevoking(null)}
        onConfirm={() =>
          revoking &&
          revoke.mutate(revoking.uuid, { onSuccess: () => setRevoking(null) })
        }
      />
    </Card>
  );
}

function ConnectionRow({
  connection: c,
  canManage,
  busy,
  onRefresh,
  onRevoke,
}: {
  connection: MessoraConnection;
  canManage: boolean;
  busy: boolean;
  onRefresh: () => void;
  onRevoke: () => void;
}) {
  const { t } = useLocale();
  const reason = REASONS.has(c.disconnect_reason)
    ? c.disconnect_reason
    : "disconnected";
  return (
    <div className="rounded-lg border p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="font-medium">{c.workspace.name}</span>
          <Badge variant={STATUS_VARIANT[c.status]}>
            {t(`channels.messora.status.${c.status}`)}
          </Badge>
        </div>
        {canManage && c.status !== "disconnected" ? (
          <div className="flex gap-2">
            <Button
              variant="ghost"
              size="sm"
              disabled={busy}
              onClick={onRefresh}
            >
              <RefreshCw className="size-4" />
              {t("channels.messora.refresh")}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              disabled={busy}
              onClick={onRevoke}
            >
              <Unplug className="size-4" />
              {t("channels.actions.disconnect")}
            </Button>
          </div>
        ) : null}
      </div>

      {c.status === "pending" ? (
        <p className="text-muted-foreground mt-2 text-sm">
          {t("channels.messora.pending")}
        </p>
      ) : null}
      {c.status === "disconnected" ? (
        <Alert variant="destructive" className="mt-3">
          <AlertDescription>
            {t(`channels.messora.reason.${reason}`)}
          </AlertDescription>
        </Alert>
      ) : null}

      {c.numbers.length > 0 ? (
        <ul className="mt-3 space-y-2">
          {c.numbers.map((n) => (
            <NumberRow key={n.phone_number_id} number={n} />
          ))}
        </ul>
      ) : c.status === "active" ? (
        <p className="text-muted-foreground mt-2 text-sm">
          {t("channels.messora.no_numbers")}
        </p>
      ) : null}
    </div>
  );
}

function NumberRow({ number: n }: { number: MessoraNumber }) {
  const { t } = useLocale();
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 text-sm">
      <div>
        <span className="font-medium">{n.display_phone_number}</span>
        {n.verified_name ? (
          <span className="text-muted-foreground"> · {n.verified_name}</span>
        ) : null}
        {!n.active ? (
          <Badge variant="outline" className="ml-2">
            {t("channels.messora.number_closed")}
          </Badge>
        ) : null}
      </div>
      <div className="text-muted-foreground flex gap-3">
        <span>
          {t("channels.messora.ai_replies")}:{" "}
          {t(`channels.messora.owner.${n.ai_replies}`)}
        </span>
        <span>
          {t("channels.messora.automations")}:{" "}
          {t(`channels.messora.owner.${n.automations}`)}
        </span>
      </div>
    </li>
  );
}

/**
 * Shows the result the OAuth callback put in the address
 * (`?messora=pending` or `?messora_error=<code>`) once, then removes it.
 */
function useCallbackNotice() {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const ok = params.get("messora");
    const error = params.get("messora_error");
    if (!ok && !error) return;
    if (error) {
      const code = CALLBACK_ERRORS.has(error) ? error : "unavailable";
      appToast.error(t(`channels.messora.error.${code}`));
    } else if (ok === "pending") {
      appToast.info(t("channels.messora.toast.pending"));
    }
    params.delete("messora");
    params.delete("messora_error");
    params.delete("connection");
    const rest = params.toString();
    router.replace(rest ? `${pathname}?${rest}` : pathname);
  }, [t, router, pathname]);
}
