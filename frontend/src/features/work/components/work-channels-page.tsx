"use client";

import {
  Building2,
  FolderKanban,
  Megaphone,
  MessagesSquare,
  Plus,
  UsersRound,
} from "lucide-react";
import {
  notFound,
  usePathname,
  useRouter,
  useSearchParams,
} from "next/navigation";
import { useCallback, useEffect, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { permissions } from "@/config/permissions";
import { shortAgo } from "@/features/inbox/lib/format";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { ChannelThreadPane } from "@/features/work/components/channel-thread-pane";
import {
  useAvailableWorkChannels,
  useOpenWorkChannel,
  useWorkChannelsList,
} from "@/features/work/hooks/use-channels";
import type { WorkChannelAvailableScope } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";
import { appToast } from "@/providers/toast-provider";

const SCOPE_ICON = {
  department: Building2,
  team: UsersRound,
  project: FolderKanban,
} as const;

/** Work management chat channels (`/work/channels`, TMS-39). */
export function WorkChannelsPage() {
  const { t, locale } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const { active } = useActiveOrganization();
  const { can } = usePermission();

  const canAccess = can(permissions.tenant.work.access);
  const channels = useWorkChannelsList();
  const [opening, setOpening] = useState(false);
  const [containerEl, setContainerEl] = useState<HTMLDivElement | null>(null);
  const [containerHeight, setContainerHeight] = useState<number | null>(null);

  useEffect(() => {
    if (!containerEl) return;

    const updateHeight = () => {
      const top = containerEl.getBoundingClientRect().top + window.scrollY;
      const nextHeight = Math.max(0, Math.floor(window.innerHeight - top));
      setContainerHeight((prev) => (prev === nextHeight ? prev : nextHeight));
    };

    updateHeight();
    window.addEventListener("resize", updateHeight);

    let observer: ResizeObserver | undefined;
    if (typeof ResizeObserver !== "undefined") {
      observer = new ResizeObserver(updateHeight);
      observer.observe(document.body);
    }

    return () => {
      window.removeEventListener("resize", updateHeight);
      observer?.disconnect();
    };
  }, [containerEl]);

  const activeUuid = params.get("channel");
  const select = useCallback(
    (uuid: string | null) => {
      const next = new URLSearchParams(params.toString());
      if (uuid) next.set("channel", uuid);
      else next.delete("channel");
      const qs = next.toString();
      router.replace(qs ? `${pathname}?${qs}` : pathname, { scroll: false });
    },
    [params, pathname, router],
  );

  if (!active || !canAccess) {
    return (
      <ErrorState
        title={t("common.error_forbidden")}
        description={t("work.forbidden")}
      />
    );
  }

  if (
    channels.isError &&
    isApiError(channels.error) &&
    channels.error.isNotFound
  ) {
    notFound();
  }

  const items = channels.data?.items ?? [];
  const activeChannel = items.find((c) => c.uuid === activeUuid);

  return (
    <div
      ref={setContainerEl}
      style={
        containerHeight !== null
          ? { height: `${containerHeight}px` }
          : undefined
      }
      className="bg-background -mx-4 -mb-6 flex h-[calc(100svh-4.5rem)] min-h-[320px] overflow-hidden border-t md:-mx-6"
    >
      <section
        className={cn(
          "flex w-full shrink-0 flex-col border-r md:w-[320px] xl:w-[360px]",
          activeUuid && "hidden md:flex",
        )}
        aria-label={t("work.channels.list_label")}
      >
        <div className="flex items-center justify-between gap-2 border-b p-3">
          <h1 className="truncate text-sm font-semibold">
            {t("work.channels.title")}
          </h1>
          <Button size="sm" onClick={() => setOpening(true)}>
            <Plus className="size-4" />
            {t("work.channels.open")}
          </Button>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto">
          {channels.isLoading ? (
            <Loading />
          ) : channels.isError ? (
            <div className="flex flex-col items-center gap-2 p-8 text-center">
              <p className="text-muted-foreground text-sm">
                {t("work.channels.load_failed")}
              </p>
              <Button
                size="sm"
                variant="outline"
                onClick={() => void channels.refetch()}
              >
                {t("work.channels.retry")}
              </Button>
            </div>
          ) : items.length === 0 ? (
            <div className="flex h-full flex-col items-center justify-center gap-1.5 p-8 text-center">
              <MessagesSquare className="text-muted-foreground mb-1 size-8" />
              <p className="text-sm font-medium">{t("work.channels.empty")}</p>
              <p className="text-muted-foreground text-xs">
                {t("work.channels.empty_hint")}
              </p>
            </div>
          ) : (
            <ul>
              {items.map((ch) => {
                const Icon = ch.announcement
                  ? Megaphone
                  : (SCOPE_ICON[ch.scope] ?? MessagesSquare);
                const unread = ch.unread ?? 0;
                const selected = ch.uuid === activeUuid;
                return (
                  <li key={ch.uuid}>
                    <button
                      type="button"
                      onClick={() => select(ch.uuid)}
                      aria-current={selected ? "true" : undefined}
                      className={cn(
                        "hover:bg-muted/60 focus-visible:ring-ring relative flex w-full items-center gap-3 border-b px-3 py-2.5 text-left transition-colors focus-visible:ring-2 focus-visible:outline-none focus-visible:ring-inset",
                        selected &&
                          "bg-accent text-accent-foreground hover:bg-accent before:bg-primary before:absolute before:inset-y-1.5 before:left-0 before:w-1 before:rounded-r-full",
                      )}
                    >
                      <span
                        className={cn(
                          "flex size-9 shrink-0 items-center justify-center rounded-full transition-colors",
                          selected
                            ? "bg-primary text-primary-foreground"
                            : "bg-muted text-muted-foreground",
                        )}
                      >
                        <Icon className="size-4" />
                      </span>
                      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                        <span
                          className={cn(
                            "truncate text-sm",
                            unread > 0
                              ? "text-foreground font-bold"
                              : selected
                                ? "font-semibold"
                                : "font-medium",
                          )}
                        >
                          {ch.title}
                        </span>
                        <span
                          className={cn(
                            "truncate text-xs",
                            unread > 0
                              ? "text-foreground/80 font-medium"
                              : "text-muted-foreground",
                          )}
                        >
                          {[
                            ch.announcement
                              ? t("work.channels.announcement")
                              : null,
                            t(`work.channels.scope_${ch.scope}`),
                            ch.updated_at
                              ? shortAgo(ch.updated_at, locale)
                              : null,
                          ]
                            .filter(Boolean)
                            .join(" · ")}
                        </span>
                      </span>
                      {unread > 0 ? (
                        <Badge
                          variant="default"
                          className="bg-primary text-primary-foreground h-5 min-w-5 shrink-0 justify-center rounded-full px-1.5 text-[11px] font-semibold tabular-nums"
                        >
                          {unread > 99 ? "99+" : unread}
                        </Badge>
                      ) : null}
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </section>

      <section
        className={cn(
          "flex min-w-0 flex-1 flex-col",
          !activeUuid && "hidden md:flex",
        )}
      >
        {activeChannel ? (
          <ChannelThreadPane
            channel={activeChannel}
            onBack={() => select(null)}
          />
        ) : (
          <div className="flex h-full flex-col items-center justify-center gap-1.5 p-8 text-center">
            <MessagesSquare className="text-muted-foreground mb-1 size-8" />
            <p className="text-sm font-medium">{t("work.channels.title")}</p>
            <p className="text-muted-foreground text-xs">
              {t("work.channels.select_hint")}
            </p>
          </div>
        )}
      </section>

      <OpenChannelDialog
        open={opening}
        onOpenChange={setOpening}
        onOpened={(uuid) => {
          setOpening(false);
          select(uuid);
        }}
      />
    </div>
  );
}

function OpenChannelDialog({
  open,
  onOpenChange,
  onOpened,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onOpened: (channelUuid: string) => void;
}) {
  const { t } = useLocale();
  const available = useAvailableWorkChannels(open);
  const openChannel = useOpenWorkChannel();

  const pick = (item: WorkChannelAvailableScope) => {
    if (openChannel.isPending) return;
    openChannel.mutate(
      {
        scope: item.scope,
        uuid: item.uuid,
        announcement: item.announcement,
      },
      {
        onSuccess: (ch) => onOpened(ch.uuid),
        onError: (err) =>
          appToast.error(
            isApiError(err) ? err.message : t("work.channels.open_failed"),
          ),
      },
    );
  };

  const items = available.data?.items ?? [];

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t("work.channels.open_title")}</DialogTitle>
          <DialogDescription>
            {t("work.channels.open_description")}
          </DialogDescription>
        </DialogHeader>
        <div className="max-h-72 overflow-y-auto">
          {available.isLoading ? (
            <Loading />
          ) : available.isError ? (
            <p className="text-muted-foreground py-6 text-center text-sm">
              {t("work.channels.load_failed")}
            </p>
          ) : items.length === 0 ? (
            <p className="text-muted-foreground py-6 text-center text-sm">
              {t("work.channels.open_empty")}
            </p>
          ) : (
            <ul className="divide-y rounded-md border">
              {items.map((item) => {
                const Icon = item.announcement
                  ? Megaphone
                  : (SCOPE_ICON[item.scope] ?? MessagesSquare);
                return (
                  <li key={`${item.scope}:${item.uuid}:${item.announcement}`}>
                    <button
                      type="button"
                      disabled={openChannel.isPending}
                      onClick={() => pick(item)}
                      className="hover:bg-muted/60 flex w-full items-center gap-3 px-3 py-2.5 text-left disabled:opacity-50"
                    >
                      <Icon className="text-muted-foreground size-4 shrink-0" />
                      <span className="min-w-0 flex-1 truncate text-sm font-medium">
                        {item.name}
                      </span>
                      <span className="text-muted-foreground shrink-0 text-xs">
                        {item.announcement
                          ? `${t("work.channels.announcement")} · `
                          : null}
                        {t(`work.channels.scope_${item.scope}`)}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
