"use client";

import { Paperclip, X } from "lucide-react";
import { useRef, useState, type ReactNode } from "react";

import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useUnsavedChangesGuard } from "@/hooks/use-unsaved-changes-guard";
import { portalErrorKey } from "@/features/work/lib/portal-errors";
import type { PortalMessage } from "@/features/work/services/portal.service";
import { fileSize, uuid } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** Limits of `POST /v1/work/portal/{organization}/requests/{uuid}/messages`. */
const MAX_FILES = 5;
const MAX_LENGTH = 10_000;

const empty = (): PortalMessage => ({ content: "", key: uuid(), files: [] });

/** A message with its files, for a new request and for an answer. */
export function PortalComposer({
  label,
  submitLabel,
  textRequired = false,
  ready = true,
  pending,
  error,
  children,
  onSend,
}: {
  label: string;
  submitLabel: string;
  textRequired?: boolean;
  /** The fields above the message are filled in. */
  ready?: boolean;
  pending: boolean;
  error: unknown;
  children?: ReactNode;
  /** The form empties once this is done and stays as it is when it fails. */
  onSend: (message: PortalMessage) => Promise<unknown>;
}) {
  const { t } = useLocale();
  const input = useRef<HTMLInputElement>(null);
  const [message, setMessage] = useState(empty);
  const [tooMany, setTooMany] = useState(false);
  const [sentKey, setSentKey] = useState("");
  const { content, files } = message;
  const text = content.trim();
  const complete =
    ready && Boolean(text || (!textRequired && files.length > 0));
  useUnsavedChangesGuard(Boolean(text || files.length) && !pending);

  // The key belongs to this very message: sending the same again after a lost
  // answer stores nothing twice, a changed one is a new message.
  const change = (patch: Partial<PortalMessage>) =>
    setMessage((old) => ({ ...old, ...patch, key: uuid() }));

  const send = async () => {
    setSentKey(message.key);
    try {
      await onSend({ ...message, content: text });
      setMessage(empty());
      setTooMany(false);
    } catch {
      // Shown below from `error`.
    }
  };

  return (
    <form
      className="grid gap-4"
      onSubmit={(event) => {
        event.preventDefault();
        if (complete && !pending) void send();
      }}
    >
      {children}
      <div className="grid gap-1.5">
        <Label htmlFor="portal-message">{label}</Label>
        <Textarea
          id="portal-message"
          rows={5}
          value={content}
          maxLength={MAX_LENGTH}
          disabled={pending}
          onChange={(event) => change({ content: event.target.value })}
        />
      </div>
      {files.length ? (
        <ul className="grid gap-1.5">
          {files.map((file, index) => (
            <li
              key={`${index}-${file.name}`}
              className="bg-muted/50 flex items-center gap-2 rounded-md border px-3 py-1 text-sm"
            >
              <Paperclip className="text-muted-foreground size-4 shrink-0" />
              <span className="min-w-0 flex-1 truncate">{file.name}</span>
              <span className="text-muted-foreground shrink-0 text-xs">
                {fileSize(file.size)}
              </span>
              <Button
                type="button"
                size="icon"
                variant="ghost"
                className="size-8"
                disabled={pending}
                aria-label={t("work.portal.remove_file", { name: file.name })}
                onClick={() => {
                  setTooMany(false);
                  change({ files: files.filter((_, i) => i !== index) });
                }}
              >
                <X className="size-4" />
              </Button>
            </li>
          ))}
        </ul>
      ) : null}
      {tooMany ? (
        <p role="alert" className="text-destructive text-sm">
          {t("work.portal.too_many_files", { count: MAX_FILES })}
        </p>
      ) : null}
      {/* A changed message is a new one: the old refusal no longer applies. */}
      {error && sentKey === message.key ? (
        <Alert variant="destructive">
          <AlertDescription>{t(portalErrorKey(error))}</AlertDescription>
        </Alert>
      ) : null}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <input
          ref={input}
          type="file"
          multiple
          hidden
          aria-label={t("work.portal.add_files")}
          onChange={(event) => {
            const all = [...files, ...Array.from(event.target.files ?? [])];
            event.target.value = "";
            setTooMany(all.length > MAX_FILES);
            change({ files: all.slice(0, MAX_FILES) });
          }}
        />
        <Button
          type="button"
          variant="outline"
          disabled={pending || files.length >= MAX_FILES}
          onClick={() => input.current?.click()}
        >
          <Paperclip className="size-4" />
          {t("work.portal.add_files")}
        </Button>
        <Button type="submit" disabled={!complete || pending}>
          {t(pending ? "work.portal.sending" : submitLabel)}
        </Button>
      </div>
    </form>
  );
}
