"use client";

import { FileText, Paperclip, ShieldAlert, X } from "lucide-react";
import { useRef } from "react";

import { Button } from "@/components/ui/button";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

export type ChatFile = {
  uuid: string;
  filename: string;
  size_bytes: number;
  quarantined: boolean;
};

function size(bytes: number) {
  return bytes < 1024 * 1024
    ? `${Math.max(1, Math.round(bytes / 1024))} KB`
    : `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** The files of one message; a quarantined file cannot be opened. */
export function MessageFiles({
  files,
  onOpen,
}: {
  files?: ChatFile[];
  onOpen: (fileUuid: string) => void;
}) {
  const { t } = useLocale();
  if (!files?.length) return null;
  return (
    <ul className="flex flex-col items-start gap-1">
      {files.map((f) => (
        <li key={f.uuid}>
          <button
            type="button"
            disabled={f.quarantined}
            onClick={() => onOpen(f.uuid)}
            title={f.quarantined ? t("team_chat.file_quarantined") : f.filename}
            className="bg-card hover:bg-muted focus-visible:ring-ring disabled:text-destructive flex max-w-[280px] items-center gap-2 rounded-lg border px-2.5 py-1.5 text-left text-xs focus-visible:ring-2 focus-visible:outline-none"
          >
            {f.quarantined ? (
              <ShieldAlert className="size-4 shrink-0" />
            ) : (
              <FileText className="size-4 shrink-0" />
            )}
            <span className="truncate">{f.filename}</span>
            <span className="text-muted-foreground shrink-0">
              {f.quarantined
                ? t("team_chat.file_quarantined")
                : size(f.size_bytes)}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}

// What the server accepts (attachments/usecase/policy.go). Checked when the
// file is picked, or the message would go without it.
const DOCUMENTS =
  /\.(pdf|zip|json|rtf|gz|docx?|xlsx?|pptx?|odt|ods|txt|csv|md)$/i;
const accepted = (f: File) =>
  DOCUMENTS.test(f.name) || /^(image|audio|video)\//.test(f.type);

/** Paperclip of a composer; the chosen file is shown until it is sent. */
export function FilePicker({
  file,
  onPick,
  disabled,
}: {
  file: File | null;
  onPick: (file: File | null) => void;
  disabled?: boolean;
}) {
  const { t } = useLocale();
  const input = useRef<HTMLInputElement>(null);
  return (
    <>
      <input
        ref={input}
        type="file"
        hidden
        onChange={(e) => {
          const picked = e.target.files?.[0] ?? null;
          e.target.value = "";
          if (picked && !accepted(picked)) {
            appToast.error(t("team_chat.file_unsupported"));
            return;
          }
          onPick(picked);
        }}
      />
      <Button
        type="button"
        variant="ghost"
        size="icon"
        className="shrink-0 rounded-full"
        disabled={disabled}
        onClick={() => input.current?.click()}
        aria-label={t("team_chat.attach_file")}
        title={t("team_chat.attach_file")}
      >
        <Paperclip className="size-4" />
      </Button>
      {file ? (
        <span className="bg-muted flex max-w-[180px] items-center gap-1 self-center rounded-full px-2 py-1 text-xs">
          <span className="truncate">{file.name}</span>
          <button
            type="button"
            onClick={() => onPick(null)}
            aria-label={t("team_chat.remove_file")}
            className="hover:text-destructive rounded"
          >
            <X className="size-3" />
          </button>
        </span>
      ) : null}
    </>
  );
}
