"use client";

import {
  Loader2,
  MessageSquareReply,
  SendHorizontal,
  Trash2,
} from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

/** Opens and closes a message's thread; shows how many replies it has. */
export function RepliesToggle({
  count,
  open,
  onToggle,
}: {
  count: number;
  open: boolean;
  onToggle: () => void;
}) {
  const { t } = useLocale();
  return (
    <button
      type="button"
      onClick={onToggle}
      aria-expanded={open}
      className={cn(
        "hover:text-foreground focus-visible:ring-ring flex items-center gap-1 rounded text-[11px] focus-visible:ring-2 focus-visible:outline-none",
        count > 0 ? "text-signal-text font-medium" : "text-muted-foreground",
      )}
    >
      <MessageSquareReply className="size-3" />
      {count > 0 ? t("team_chat.replies", { count }) : t("team_chat.reply")}
    </button>
  );
}

export type Reply = {
  uuid: string;
  body: string;
  name: string;
  time: string;
  mine: boolean;
};

/** The replies under a message, oldest first, with their own composer. */
export function RepliesPanel({
  items,
  loading,
  failed,
  closed = false,
  sending,
  onSend,
  onDelete,
}: {
  items: Reply[];
  loading: boolean;
  failed: boolean;
  closed?: boolean;
  sending: boolean;
  /** Resolves to true when sent, so the text is cleared. */
  onSend: (body: string) => Promise<boolean>;
  onDelete?: (uuid: string) => void;
}) {
  const { t } = useLocale();
  const [text, setText] = useState("");
  const ok = Boolean(text.trim()) && !sending;
  const submit = async () => {
    if (ok && (await onSend(text.trim()))) setText("");
  };

  return (
    <div className="border-border mt-1 flex w-full min-w-[260px] flex-col gap-2 border-l-2 pl-3 text-left">
      {loading ? (
        <Loader2 className="text-muted-foreground size-4 animate-spin" />
      ) : failed ? (
        <p className="text-muted-foreground text-xs">
          {t("team_chat.load_failed")}
        </p>
      ) : (
        <ul className="flex flex-col gap-1.5">
          {items.map((r) => (
            <li key={r.uuid} className="group/reply text-sm">
              <div className="text-muted-foreground flex items-center gap-1.5 text-[11px]">
                <span className="font-medium">{r.name}</span>
                <span>{r.time}</span>
                {r.mine && onDelete ? (
                  <button
                    type="button"
                    onClick={() => onDelete(r.uuid)}
                    aria-label={t("team_chat.delete_reply")}
                    title={t("team_chat.delete_reply")}
                    className="hover:text-destructive rounded p-0.5 opacity-0 group-hover/reply:opacity-100 focus-visible:opacity-100 [@media(hover:none)]:opacity-100"
                  >
                    <Trash2 className="size-3" />
                  </button>
                ) : null}
              </div>
              <p className="[overflow-wrap:anywhere] whitespace-pre-wrap">
                {r.body}
              </p>
            </li>
          ))}
        </ul>
      )}
      {closed ? null : (
        <div className="flex items-end gap-2">
          <Textarea
            value={text}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={(e) => {
              if (
                e.key === "Enter" &&
                !e.shiftKey &&
                !e.nativeEvent.isComposing
              ) {
                e.preventDefault();
                void submit();
              }
            }}
            rows={1}
            maxLength={4000}
            placeholder={t("team_chat.reply_placeholder")}
            aria-label={t("team_chat.reply_placeholder")}
            className="max-h-32 min-h-9 flex-1 resize-none text-sm"
          />
          <Button
            type="button"
            size="icon"
            className="shrink-0 rounded-full"
            disabled={!ok}
            onClick={() => void submit()}
            aria-label={t("team_chat.send")}
          >
            {sending ? (
              <Loader2 className="size-4 animate-spin" />
            ) : (
              <SendHorizontal className="size-4" />
            )}
          </Button>
        </div>
      )}
    </div>
  );
}
