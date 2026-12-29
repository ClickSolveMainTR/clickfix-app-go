"use client";

import { useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useChannels } from "@/features/channels/hooks/use-channels";
import { contactsService } from "@/features/contacts/services/contacts.service";
import {
  useDeleteOutageSetting,
  useOutageSetting,
  usePutOutageSetting,
} from "@/features/work/hooks/use-projects";
import type { WorkOutageSetting } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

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

function Fields({
  project,
  setting,
}: {
  project: string;
  setting: WorkOutageSetting | null;
}) {
  const { t } = useLocale();
  const channels = useChannels();
  const inboxes = (channels.data ?? []).filter((c) => c.status === "active");
  const save = usePutOutageSetting(project);
  const remove = useDeleteOutageSetting(project);
  const [inbox, setInbox] = useState(setting?.inbox_uuid ?? "");
  const [contact, setContact] = useState(setting?.contact_uuid ?? "");
  const [confirmDisable, setConfirmDisable] = useState(false);
  const busy = save.isPending || remove.isPending;

  return (
    <div className="space-y-4">
      <p className="text-muted-foreground text-sm">
        {t(`work.projects.health.outage_requests.${setting ? "on" : "off"}`)}
      </p>
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="grid gap-1.5">
          <Label htmlFor="outage-inbox">
            {t("work.requests.fields.inbox")}
          </Label>
          <Select value={inbox} onValueChange={setInbox} disabled={busy}>
            <SelectTrigger id="outage-inbox" className="w-full">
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
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="outage-contact">
            {t("work.requests.fields.contact")}
          </Label>
          <AsyncCombobox
            id="outage-contact"
            value={contact}
            onValueChange={setContact}
            loadOptions={searchContacts}
            initialOptions={
              setting
                ? [
                    {
                      value: setting.contact_uuid,
                      label: setting.contact_name,
                    },
                  ]
                : undefined
            }
            disabled={busy}
            placeholder={t("work.requests.fields.contact_placeholder")}
          />
        </div>
      </div>
      <div className="flex gap-2">
        <Button
          type="button"
          size="sm"
          disabled={!inbox || !contact || busy}
          onClick={() =>
            save.mutate({ inbox_uuid: inbox, contact_uuid: contact })
          }
        >
          {t(
            `work.projects.health.outage_requests.${setting ? "save" : "enable"}`,
          )}
        </Button>
        {setting ? (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            className="text-destructive"
            disabled={busy}
            onClick={() => setConfirmDisable(true)}
          >
            {t("work.projects.health.outage_requests.disable")}
          </Button>
        ) : null}
      </div>
      <ConfirmDialog
        open={confirmDisable}
        title={t("work.projects.health.outage_requests.disable_confirm_title")}
        description={t(
          "work.projects.health.outage_requests.disable_confirm_description",
        )}
        confirmLabel={t("work.projects.health.outage_requests.disable")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setConfirmDisable(false)}
        onConfirm={() =>
          remove.mutate(undefined, {
            onSuccess: () => {
              setInbox("");
              setContact("");
            },
            onSettled: () => setConfirmDisable(false),
          })
        }
      />
    </div>
  );
}

/** Whether an outage opens a request, and for whom (TMS-59). */
export function OutageRequestsCard({ project }: { project: string }) {
  const { t } = useLocale();
  const query = useOutageSetting(project);
  // Somebody without the inbox permissions gets 403 and no card.
  if (query.isPending || query.isError) return null;
  return (
    <EntitySectionCard
      title={t("work.projects.health.outage_requests.title")}
      description={t("work.projects.health.outage_requests.description")}
    >
      <Fields project={project} setting={query.data ?? null} />
    </EntitySectionCard>
  );
}
