"use client";

import { useQueryClient, type QueryKey } from "@tanstack/react-query";
import { useCallback, useEffect, useRef } from "react";

import { realtimeConfig } from "@/config/realtime";
import { useChannel } from "@/hooks/use-realtime";
import type { RealtimeMessage } from "@/lib/realtime";

export type UseWorkLiveOptions = {
  /** Message types that trigger invalidation (all types when omitted). */
  events?: readonly string[];
  enabled?: boolean;
  /** Called before invalidating; return false to skip invalidation for this message. */
  onEvent?: (message: RealtimeMessage) => boolean | void;
  /** Called whenever a matching message or resubscribe triggers invalidation. */
  onInvalidate?: () => void;
};

/**
 * Subscribe to a work realtime channel and invalidate the given TanStack Query
 * keys on matching messages and on subscription recovery/reconnect (not on the
 * initial subscribe).
 */
export function useWorkLive(
  channel: string | null | undefined,
  queryKeys: readonly QueryKey[],
  options?: UseWorkLiveOptions,
) {
  const queryClient = useQueryClient();
  const queryKeysRef = useRef(queryKeys);
  const optionsRef = useRef(options);

  useEffect(() => {
    queryKeysRef.current = queryKeys;
    optionsRef.current = options;
  }, [queryKeys, options]);

  const invalidateAll = useCallback(() => {
    for (const queryKey of queryKeysRef.current) {
      void queryClient.invalidateQueries({ queryKey });
    }
    optionsRef.current?.onInvalidate?.();
  }, [queryClient]);

  const enabled =
    (options?.enabled ?? true) && realtimeConfig.enabled && Boolean(channel);

  useChannel(
    channel,
    (message) => {
      const allowed = optionsRef.current?.events;
      if (allowed && !allowed.includes(message.type)) return;
      if (optionsRef.current?.onEvent?.(message) === false) return;
      invalidateAll();
    },
    {
      enabled,
      onResubscribe: invalidateAll,
    },
  );
}
