"use client";

import { useMutation, useQuery } from "@tanstack/react-query";

import {
  channelsKeys,
  useInvalidateChannels,
} from "@/features/channels/hooks/use-channels";
import { messoraService } from "@/features/channels/services/messora.service";
import { useTenant } from "@/features/tenant/components/tenant-provider";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const messoraKey = (slug: string) =>
  [...channelsKeys.all(slug), "messora"] as const;

/**
 * Messora connections. A pending connection becomes active once Messora's
 * signed test event arrives, so the list is read again every few seconds
 * while one is pending.
 */
export function useMessoraConnections() {
  const { slug } = useTenant();
  return useQuery({
    queryKey: messoraKey(slug),
    queryFn: () => messoraService.list(slug),
    refetchInterval: (query) =>
      query.state.data?.connections.some((c) => c.status === "pending")
        ? 5_000
        : 60_000,
  });
}

export function useConnectMessora() {
  const { slug } = useTenant();
  return useMutation({
    mutationFn: () => messoraService.connect(slug),
    onSuccess: ({ url }) => {
      window.location.assign(url);
    },
  });
}

export function useRefreshMessora() {
  const { slug } = useTenant();
  const invalidate = useInvalidateChannels();
  return useMutation({
    mutationFn: (uuid: string) => messoraService.refresh(slug, uuid),
    onSuccess: () => invalidate(),
  });
}

export function useRevokeMessora() {
  const { slug } = useTenant();
  const { t } = useLocale();
  const invalidate = useInvalidateChannels();
  return useMutation({
    mutationFn: (uuid: string) => messoraService.revoke(slug, uuid),
    onSuccess: () => {
      invalidate();
      appToast.success(t("channels.messora.toast.revoked"));
    },
  });
}
