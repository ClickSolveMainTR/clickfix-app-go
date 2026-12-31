"use client";

import {
  ArrowLeft,
  Check,
  Loader2,
  Pencil,
  SendHorizontal,
  Trash2,
  X,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";

import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { initials } from "@/features/inbox/lib/format";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { useTeamPresence } from "@/features/presence/hooks/use-presence";
import {
  FilePicker,
  MessageFiles,
  openSignedFile,
  RepliesPanel,
  RepliesToggle,
} from "@/features/team-chat";
import { ThreadSummary } from "@/features/work/components/ai-summary";
import {
  CreateTaskButton,
  TaskFromMessageDialog,
  TaskPreviews,
  useChatTasks,
} from "@/features/work/components/chat-tasks";
import {
  channelsKeys,
  useDeleteWorkChannelMessage,
  useEditWorkChannelMessage,
  useMarkWorkChannelRead,
  useSendWorkChannelMessage,
  useSendWorkChannelReply,
  useWorkChannelMessages,
  useWorkChannelReplies,
} from "@/features/work/hooks/use-channels";
import { channelsService } from "@/features/work/services/channels.service";
import { useWorkLive } from "@/features/work/hooks/use-work-live";
import type { WorkChannel, WorkChannelMessage } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { RealtimeChannels } from "@/lib/realtime";
import { cn } from "@/lib/utils";
import { useAuth } from "@/providers/auth-provider";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const MAX_BODY_LENGTH = 8000;
/** The API counts bytes, so Turkish letters take two of the 8000. */
const tooLong = (text: string) =>
  new TextEncoder().encode(text.trim()).length > MAX_BODY_LENGTH;
const GROUP_WINDOW_MS = 5 * 60 * 1000;

function localDayKey(iso: string): string {
  const d = new Date(iso);
  return `${d.getFullYear()}-${d.getMonth()}-${d.getDate()}`;
}

function formatDayLabel(
  iso: string,
  locale: string,
  t: (key: string) => string,
): string {
  const d = new Date(iso);
  const now = new Date();
  const yesterday = new Date(now);
  yesterday.setDate(now.getDate() - 1);

  const key = localDayKey(iso);
  if (key === `${now.getFullYear()}-${now.getMonth()}-${now.getDate()}`) {
    return t("work.channels.today");
  }
  if (
    key ===
    `${yesterday.getFullYear()}-${yesterday.getMonth()}-${yesterday.getDate()}`
  ) {
    return t("work.channels.yesterday");
  }

  const tag = locale === "tr" ? "tr-TR" : "en-US";
  const sameYear = d.getFullYear() === now.getFullYear();
  return d.toLocaleDateString(tag, {
    day: "numeric",
    month: "long",
    ...(sameYear ? {} : { year: "numeric" }),
  });
}

function formatMessageTime(iso: string, locale: string): string {
  const tag = locale === "tr" ? "tr-TR" : "en-US";
  return new Date(iso).toLocaleTimeString(tag, {
    hour: "2-digit",
    minute: "2-digit",
  });
}

function isSameSenderGroup(
  prev: WorkChannelMessage | undefined,
  curr: WorkChannelMessage,
): boolean {
  if (!prev) return false;
  if (localDayKey(prev.created_at) !== localDayKey(curr.created_at)) {
    return false;
  }
  if (prev.is_ai !== curr.is_ai || prev.sender_uuid !== curr.sender_uuid) {
    return false;
  }
  const diff =
    new Date(curr.created_at).getTime() - new Date(prev.created_at).getTime();
  return diff >= 0 && diff <= GROUP_WINDOW_MS;
}

export function ChannelThreadPane({
  channel,
  onBack,
}: {
  channel: WorkChannel;
  onBack: () => void;
}) {
  const { t, locale } = useLocale();
  const { user } = useAuth();
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";

  const messages = useWorkChannelMessages(channel.uuid);
  const editMessage = useEditWorkChannelMessage(channel.uuid);
  const deleteMessage = useDeleteWorkChannelMessage(channel.uuid);
  const presence = useTeamPresence();

  const names = useMemo(
    () => new Map((presence.data ?? []).map((m) => [m.user_uuid, m.name])),
    [presence.data],
  );

  const items = messages.items;
  const newest = items[items.length - 1]?.uuid;
  // A new reply must mark the channel read too, so it is part of the marker.
  const replyCount = items.reduce((n, m) => n + (m.reply_count ?? 0), 0);
  useMarkWorkChannelRead(channel.uuid, newest && `${newest}:${replyCount}`);
  const [openThread, setOpenThread] = useState<string | null>(null);
  const tasks = useChatTasks(items);
  const [taskFrom, setTaskFrom] = useState<WorkChannelMessage | null>(null);

  useWorkLive(
    active?.uuid
      ? RealtimeChannels.workChannel(active.uuid, channel.uuid)
      : null,
    [channelsKeys.messages(slug, channel.uuid), channelsKeys.list(slug)],
    {
      events: ["work.channel.changed"],
    },
  );

  const scroller = useRef<HTMLDivElement>(null);
  const prevChannelRef = useRef<string>(channel.uuid);
  const prevNewestRef = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (prevChannelRef.current !== channel.uuid) {
      prevChannelRef.current = channel.uuid;
      prevNewestRef.current = undefined;
    }
    if (newest && newest !== prevNewestRef.current) {
      prevNewestRef.current = newest;
      const el = scroller.current;
      if (el) el.scrollTop = el.scrollHeight;
    }
  }, [channel.uuid, newest]);

  const [editing, setEditing] = useState<{ uuid: string; body: string } | null>(
    null,
  );
  const [deletingUuid, setDeletingUuid] = useState<string | null>(null);

  const fail = (err: unknown) => {
    appToast.error(
      isApiError(err) ? err.message : t("work.channels.action_failed"),
    );
  };

  const saveEdit = () => {
    if (!editing) return;
    const trimmed = editing.body.trim();
    if (!trimmed || editMessage.isPending) return;
    if (tooLong(trimmed)) {
      appToast.error(t("work.channels.too_long"));
      return;
    }
    editMessage.mutate(
      { messageUuid: editing.uuid, body: trimmed },
      {
        onSuccess: () => setEditing(null),
        onError: fail,
      },
    );
  };

  const confirmDelete = () => {
    if (!deletingUuid || deleteMessage.isPending) return;
    deleteMessage.mutate(deletingUuid, {
      onSuccess: () => {
        setDeletingUuid(null);
        appToast.success(t("work.channels.deleted_toast"));
      },
      onError: fail,
    });
  };

  return (
    <>
      <header className="flex items-center gap-2 border-b px-3 py-2.5">
        <Button
          variant="ghost"
          size="icon"
          className="md:hidden"
          onClick={onBack}
          aria-label={t("work.channels.back")}
        >
          <ArrowLeft className="size-4" />
        </Button>
        <div className="min-w-0">
          <h2 className="truncate text-sm font-semibold">{channel.title}</h2>
          <p className="text-muted-foreground truncate text-xs">
            {channel.announcement
              ? `${t("work.channels.announcement")} · `
              : null}
            {t(`work.channels.scope_${channel.scope}`)}
          </p>
        </div>
      </header>

      <div
        ref={scroller}
        className="min-h-0 flex-1 overflow-y-auto p-3"
        aria-live="polite"
      >
        {messages.isLoading ? (
          <Loading />
        ) : messages.isError ? (
          <div className="flex h-full flex-col items-center justify-center gap-2 text-center">
            <p className="text-muted-foreground text-sm">
              {t("work.channels.load_failed")}
            </p>
            <Button
              size="sm"
              variant="outline"
              onClick={() => void messages.refetch()}
            >
              {t("work.channels.retry")}
            </Button>
          </div>
        ) : items.length === 0 ? (
          <p className="text-muted-foreground flex h-full items-center justify-center text-sm">
            {t("work.channels.no_messages")}
          </p>
        ) : (
          <div className="flex min-h-full flex-col gap-3">
            {messages.hasNextPage ? (
              <div className="flex justify-center">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={messages.isFetchingNextPage}
                  onClick={() => void messages.fetchNextPage()}
                >
                  {messages.isFetchingNextPage ? (
                    <>
                      <Loader2 className="size-3.5 animate-spin" />
                      {t("work.channels.loading_older")}
                    </>
                  ) : (
                    t("work.channels.load_older")
                  )}
                </Button>
              </div>
            ) : null}

            <ul className="mt-auto flex flex-col">
              {items.map((m: WorkChannelMessage, idx: number) => {
                const prev = idx > 0 ? items[idx - 1] : undefined;
                const showDaySeparator =
                  !prev ||
                  localDayKey(prev.created_at) !== localDayKey(m.created_at);
                const grouped = isSameSenderGroup(prev, m);
                const mine = m.sender_uuid === user?.uuid && !m.is_ai;
                const isEditing = editing?.uuid === m.uuid;
                const senderName = names.get(m.sender_uuid) ?? "—";

                return (
                  <li
                    key={m.uuid}
                    className={cn(
                      "flex flex-col",
                      idx > 0 &&
                        !showDaySeparator &&
                        (grouped ? "mt-1" : "mt-3"),
                    )}
                  >
                    {showDaySeparator ? (
                      <div
                        className="my-3 flex items-center gap-3"
                        role="separator"
                      >
                        <div className="bg-border h-px flex-1" />
                        <span className="bg-muted/60 text-muted-foreground rounded-full px-2.5 py-0.5 text-[11px] font-medium">
                          {formatDayLabel(m.created_at, locale, t)}
                        </span>
                        <div className="bg-border h-px flex-1" />
                      </div>
                    ) : null}

                    <div
                      className={cn(
                        "group flex max-w-[85%] min-w-0 flex-col gap-1 sm:max-w-[520px]",
                        mine ? "items-end self-end" : "items-start self-start",
                      )}
                    >
                      {!mine && !grouped ? (
                        <div className="mb-0.5 flex items-center gap-2">
                          <Avatar className="size-6">
                            <AvatarFallback className="text-[10px] font-semibold">
                              {initials(senderName)}
                            </AvatarFallback>
                          </Avatar>
                          <span className="text-muted-foreground text-xs font-medium">
                            {senderName}
                          </span>
                        </div>
                      ) : null}

                      {isEditing ? (
                        <div className="flex w-full min-w-[240px] flex-col gap-1.5">
                          <Textarea
                            value={editing.body}
                            onChange={(e) =>
                              setEditing({ uuid: m.uuid, body: e.target.value })
                            }
                            onKeyDown={(e) => {
                              if (e.key === "Escape") {
                                e.preventDefault();
                                setEditing(null);
                              }
                              if (
                                e.key === "Enter" &&
                                !e.shiftKey &&
                                !e.nativeEvent.isComposing
                              ) {
                                e.preventDefault();
                                saveEdit();
                              }
                            }}
                            autoFocus
                            onFocus={(e) => {
                              const end = e.target.value.length;
                              e.target.setSelectionRange(end, end);
                            }}
                            rows={2}
                            maxLength={MAX_BODY_LENGTH}
                            className="text-sm"
                            disabled={editMessage.isPending}
                          />
                          <div className="flex justify-end gap-1.5">
                            <Button
                              type="button"
                              size="sm"
                              variant="ghost"
                              onClick={() => setEditing(null)}
                              disabled={editMessage.isPending}
                            >
                              <X className="size-3.5" />
                              {t("work.channels.cancel")}
                            </Button>
                            <Button
                              type="button"
                              size="sm"
                              onClick={saveEdit}
                              disabled={
                                !editing.body.trim() || editMessage.isPending
                              }
                            >
                              <Check className="size-3.5" />
                              {t("work.channels.save")}
                            </Button>
                          </div>
                        </div>
                      ) : (
                        <div
                          className={cn(
                            "max-w-full rounded-2xl px-3.5 py-2 text-sm [overflow-wrap:anywhere] break-words whitespace-pre-wrap",
                            mine
                              ? "bg-primary text-primary-foreground"
                              : "bg-card border",
                          )}
                        >
                          {m.deleted ? (
                            <span className="italic opacity-70">
                              {t("work.channels.deleted")}
                            </span>
                          ) : (
                            m.body
                          )}
                        </div>
                      )}

                      <div className="text-muted-foreground flex items-center gap-1.5 text-[11px]">
                        <span>
                          {[
                            formatMessageTime(m.created_at, locale),
                            m.edited_at ? t("work.channels.edited") : null,
                          ]
                            .filter(Boolean)
                            .join(" · ")}
                        </span>
                        {mine && !isEditing && !m.deleted ? (
                          <span className="flex items-center gap-0.5 opacity-0 transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 focus-within:opacity-100 [@media(hover:none)]:opacity-100">
                            {channel.can_post ? (
                              <button
                                type="button"
                                onClick={() =>
                                  setEditing({ uuid: m.uuid, body: m.body })
                                }
                                aria-label={t("work.channels.edit")}
                                title={t("work.channels.edit")}
                                className="hover:bg-muted hover:text-foreground focus-visible:ring-ring rounded p-1 focus-visible:ring-2 focus-visible:outline-none"
                              >
                                <Pencil className="size-3" />
                              </button>
                            ) : null}
                            <button
                              type="button"
                              onClick={() => setDeletingUuid(m.uuid)}
                              aria-label={t("work.channels.delete")}
                              title={t("work.channels.delete")}
                              className="hover:bg-muted hover:text-destructive focus-visible:ring-ring rounded p-1 focus-visible:ring-2 focus-visible:outline-none"
                            >
                              <Trash2 className="size-3" />
                            </button>
                          </span>
                        ) : null}
                        {channel.can_post || (m.reply_count ?? 0) > 0 ? (
                          <RepliesToggle
                            count={m.reply_count ?? 0}
                            open={openThread === m.uuid}
                            onToggle={() =>
                              setOpenThread(
                                openThread === m.uuid ? null : m.uuid,
                              )
                            }
                          />
                        ) : null}
                      </div>
                      {m.deleted ? null : <TaskPreviews tasks={tasks.of(m)} />}
                      {tasks.enabled && !m.deleted ? (
                        <CreateTaskButton onClick={() => setTaskFrom(m)} />
                      ) : null}
                      <MessageFiles
                        files={m.files}
                        onOpen={(file) =>
                          void openSignedFile(() =>
                            channelsService.fileUrl(
                              active?.slug ?? "",
                              channel.uuid,
                              m.uuid,
                              file,
                              { silent: true },
                            ),
                          ).catch((err: unknown) =>
                            appToast.error(
                              isApiError(err)
                                ? err.message
                                : t("work.channels.action_failed"),
                            ),
                          )
                        }
                      />
                      {openThread === m.uuid && m.reply_count ? (
                        <ThreadSummary channel={channel} message={m.uuid} />
                      ) : null}
                      {openThread === m.uuid ? (
                        <ChannelReplies
                          uuid={channel.uuid}
                          messageUuid={m.uuid}
                          names={names}
                          closed={Boolean(m.deleted) || !channel.can_post}
                          onDelete={setDeletingUuid}
                        />
                      ) : null}
                    </div>
                  </li>
                );
              })}
            </ul>
          </div>
        )}
      </div>

      {channel.can_post ? (
        <ChannelComposer uuid={channel.uuid} />
      ) : (
        <p className="text-muted-foreground border-t p-3 text-center text-xs">
          {t("work.channels.read_only")}
        </p>
      )}

      {taskFrom ? (
        <TaskFromMessageDialog
          message={taskFrom}
          onClose={() => setTaskFrom(null)}
        />
      ) : null}

      <ConfirmDialog
        open={Boolean(deletingUuid)}
        title={t("work.channels.delete_title")}
        description={t("work.channels.delete_description")}
        confirmLabel={t("work.channels.delete")}
        variant="destructive"
        isPending={deleteMessage.isPending}
        onConfirm={confirmDelete}
        onCancel={() => setDeletingUuid(null)}
      />
    </>
  );
}

function ChannelReplies({
  uuid,
  messageUuid,
  names,
  closed,
  onDelete,
}: {
  uuid: string;
  messageUuid: string;
  names: Map<string, string>;
  closed: boolean;
  onDelete: (uuid: string) => void;
}) {
  const { t, locale } = useLocale();
  const { user } = useAuth();
  const replies = useWorkChannelReplies(uuid, messageUuid);
  const send = useSendWorkChannelReply(uuid, messageUuid);
  return (
    <RepliesPanel
      items={replies.items.map((r) => ({
        uuid: r.uuid,
        body: r.body,
        name: names.get(r.sender_uuid) ?? "—",
        time: formatMessageTime(r.created_at, locale),
        mine: r.sender_uuid === user?.uuid,
      }))}
      loading={replies.isLoading}
      failed={replies.isError}
      closed={closed}
      sending={send.isPending}
      onSend={(body) =>
        send.mutateAsync(body).then(
          () => true,
          (err: unknown) => {
            appToast.error(
              isApiError(err) ? err.message : t("work.channels.action_failed"),
            );
            return false;
          },
        )
      }
      onDelete={onDelete}
    />
  );
}

function ChannelComposer({ uuid }: { uuid: string }) {
  const { t } = useLocale();
  const send = useSendWorkChannelMessage(uuid);
  const [text, setText] = useState("");
  const [file, setFile] = useState<File | null>(null);
  // A file may go without a text: its name then stands for the message.
  const ok = Boolean(text.trim() || file) && !send.isPending;

  const submit = () => {
    if (!ok) return;
    if (tooLong(text)) {
      appToast.error(t("work.channels.too_long"));
      return;
    }
    const fail = (err: unknown) =>
      appToast.error(
        isApiError(err) ? err.message : t("work.channels.action_failed"),
      );
    send.mutate(
      { body: text.trim() || file!.name, file },
      {
        onSuccess: ({ uploadError }) => {
          setText("");
          setFile(null);
          if (uploadError) fail(uploadError);
        },
        onError: fail,
      },
    );
  };

  return (
    <div className="flex items-end gap-2 border-t p-3">
      <FilePicker file={file} onPick={setFile} disabled={send.isPending} />
      <Textarea
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
            e.preventDefault();
            submit();
          }
        }}
        placeholder={t("work.channels.placeholder")}
        rows={1}
        maxLength={MAX_BODY_LENGTH}
        className="max-h-32 min-h-10 resize-none text-sm"
        disabled={send.isPending}
      />
      <Button
        type="button"
        size="icon"
        onClick={submit}
        disabled={!ok}
        aria-label={t("work.channels.send")}
      >
        {send.isPending ? (
          <Loader2 className="size-4 animate-spin" />
        ) : (
          <SendHorizontal className="size-4" />
        )}
      </Button>
    </div>
  );
}
