"use client";

import { useState } from "react";

import { AppDialog } from "@/components/dialogs/app-dialog";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { useChannels } from "@/features/channels/hooks/use-channels";
import { contactsService } from "@/features/contacts/services/contacts.service";
import { inboxService } from "@/features/inbox/services/inbox.service";
import { ItemChip } from "@/features/work/components/task-parts";
import { useCreateRequest } from "@/features/work/hooks/use-requests";
import type { WorkConfigItem, WorkProjectDetail } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const NONE = "none";

async function searchContacts(q: string) {
  const page = await contactsService.list({
    limit: 20,
    offset: 0,
    q: q || undefined,
  });
  return page.items.map((contact) => ({
    value: contact.uuid,
    label: contact.name || contact.email || contact.phone || "—",
    description: contact.company?.name ?? contact.email ?? undefined,
  }));
}

/**
 * "Talep aç": opens a conversation for a customer in the project (TMS-46), for
 * example after a phone call. What they said goes in as an internal note.
 */
export function RequestCreateDialog({
  project,
  categories,
  onClose,
  onCreated,
}: {
  project: WorkProjectDetail;
  categories: WorkConfigItem[];
  onClose: () => void;
  onCreated: (uuid: string) => void;
}) {
  const { t } = useLocale();
  const channels = useChannels();
  const inboxes = (channels.data ?? []).filter((c) => c.status === "active");
  const create = useCreateRequest(project.uuid);
  const [contact, setContact] = useState("");
  const [inbox, setInbox] = useState("");
  const [subject, setSubject] = useState("");
  const [category, setCategory] = useState(NONE);
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  // Opened already; only the note failed. Trying again must not open another.
  const [opened, setOpened] = useState<string | null>(null);
  const selected = inbox || inboxes[0]?.uuid || "";
  const ready = Boolean(contact && selected && subject.trim());

  const submit = async () => {
    setBusy(true);
    let uuid = opened;
    try {
      if (!uuid) {
        const link = await create.mutateAsync({
          contact_uuid: contact,
          inbox_uuid: selected,
          subject: subject.trim(),
          ...(category === NONE ? {} : { category_uuid: category }),
        });
        uuid = link.request?.uuid ?? null;
        setOpened(uuid);
      }
      if (uuid && note.trim()) {
        await inboxService.post(uuid, { content: note.trim(), private: true });
      }
    } catch {
      // The request hook and the API client have said why.
      if (uuid) appToast.error(t("work.requests.note_failed"));
      return;
    } finally {
      setBusy(false);
    }
    onClose();
    if (uuid) onCreated(uuid);
  };

  return (
    <AppDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t("work.requests.create_title")}
      description={t("work.requests.create_description", {
        name: project.name,
      })}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button
            type="submit"
            form="work-request-create"
            disabled={!ready || busy}
          >
            {t(opened ? "work.requests.retry_note" : "work.requests.create")}
          </Button>
        </>
      }
    >
      <form
        id="work-request-create"
        className="grid gap-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (ready && !busy) void submit();
        }}
      >
        <div className="grid gap-1.5">
          <Label htmlFor="request-contact">
            {t("work.requests.fields.contact")}
          </Label>
          <AsyncCombobox
            id="request-contact"
            value={contact}
            onValueChange={setContact}
            loadOptions={searchContacts}
            disabled={Boolean(opened)}
            placeholder={t("work.requests.fields.contact_placeholder")}
          />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="request-subject">
            {t("work.requests.fields.subject")}
          </Label>
          <Input
            id="request-subject"
            value={subject}
            maxLength={500}
            disabled={Boolean(opened)}
            onChange={(event) => setSubject(event.target.value)}
          />
        </div>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <Label htmlFor="request-inbox">
              {t("work.requests.fields.inbox")}
            </Label>
            <Select
              value={selected}
              onValueChange={setInbox}
              disabled={Boolean(opened)}
            >
              <SelectTrigger id="request-inbox" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {inboxes.map((channel) => (
                  <SelectItem key={channel.uuid} value={channel.uuid}>
                    {channel.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {channels.isSuccess && !inboxes.length ? (
              <p className="text-muted-foreground text-xs">
                {t("work.requests.no_inbox")}
              </p>
            ) : null}
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="request-category">
              {t("work.requests.fields.category")}
            </Label>
            <Select
              value={category}
              onValueChange={setCategory}
              disabled={Boolean(opened)}
            >
              <SelectTrigger id="request-category" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE}>
                  {t("work.requests.no_category")}
                </SelectItem>
                {categories.map((item) => (
                  <SelectItem key={item.uuid} value={item.uuid}>
                    <ItemChip item={item} />
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="request-note">{t("work.requests.fields.note")}</Label>
          <Textarea
            id="request-note"
            rows={4}
            value={note}
            onChange={(event) => setNote(event.target.value)}
          />
          <p className="text-muted-foreground text-xs">
            {t("work.requests.fields.note_hint")}
          </p>
        </div>
      </form>
    </AppDialog>
  );
}
