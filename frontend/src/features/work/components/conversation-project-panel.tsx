"use client";

import { FolderInput, FolderKanban, X } from "lucide-react";
import Link from "next/link";
import { useCallback, useState } from "react";

import { AppDialog } from "@/components/dialogs/app-dialog";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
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
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { RequestSummary } from "@/features/work/components/ai-summary";
import { RequestSuggestion } from "@/features/work/components/request-suggestion";
import { ItemChip } from "@/features/work/components/task-parts";
import {
  WaitingActions,
  WaitingReason,
} from "@/features/work/components/waiting-requests";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import {
  useConversationRequest,
  useLinkRequest,
  useUnlinkRequest,
  useUpdateRequest,
} from "@/features/work/hooks/use-requests";
import { useWorkOverview } from "@/features/work/hooks/use-work";
import { projectsService } from "@/features/work/services/projects.service";
import type { WorkConfigItem } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

const NONE = "none";

function LinkDialog({
  conversation,
  current,
  onClose,
}: {
  conversation: string;
  /** The project it moves out of. */
  current?: string;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const slug = useActiveOrganization().active?.slug ?? "";
  const link = useLinkRequest(conversation);
  const [target, setTarget] = useState("");
  const search = useCallback(
    async (q: string) => {
      const page = await projectsService.list(slug, {
        limit: 20,
        offset: 0,
        q: q || undefined,
      });
      return page.items
        .filter((project) => project.uuid !== current)
        .map((project) => ({
          value: project.uuid,
          label: `${project.key} · ${project.name}`,
          description: project.owner_department.name,
        }));
    },
    [current, slug],
  );
  return (
    <AppDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(current ? "work.requests.move" : "work.requests.link")}
      description={t(
        current
          ? "work.requests.move_description"
          : "work.requests.link_description",
      )}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button
            type="button"
            disabled={!target || link.isPending}
            onClick={() => link.mutate(target, { onSuccess: onClose })}
          >
            {t(current ? "work.requests.move" : "work.requests.link")}
          </Button>
        </>
      }
    >
      <div className="grid gap-1.5">
        <Label htmlFor="request-project">
          {t("work.requests.fields.project")}
        </Label>
        <AsyncCombobox
          id="request-project"
          value={target}
          onValueChange={setTarget}
          loadOptions={search}
          placeholder={t("work.requests.fields.project_placeholder")}
        />
      </div>
    </AppDialog>
  );
}

function ItemSelect({
  label,
  value,
  items,
  empty,
  disabled,
  onChange,
}: {
  label: string;
  value: WorkConfigItem | null;
  items: WorkConfigItem[];
  /** Label of "none", when it may be empty. */
  empty?: string;
  disabled: boolean;
  onChange: (uuid: string | null) => void;
}) {
  return (
    <div className="grid grid-cols-[5rem_1fr] items-center gap-2">
      <span className="text-muted-foreground text-xs">{label}</span>
      <Select
        value={value?.uuid ?? NONE}
        disabled={disabled}
        onValueChange={(next) => onChange(next === NONE ? null : next)}
      >
        <SelectTrigger size="sm" className="w-full min-w-0" aria-label={label}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {empty ? <SelectItem value={NONE}>{empty}</SelectItem> : null}
          {items.map((item) => (
            <SelectItem key={item.uuid} value={item.uuid}>
              <ItemChip item={item} />
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}

/**
 * The project of a conversation in the inbox (TMS-46). One the viewer may not
 * see is not named. Only with the work management module.
 */
export function ConversationProjectPanel({
  conversation,
}: {
  conversation: {
    uuid: string;
    status: string;
    tags: readonly { uuid: string }[];
  };
}) {
  const { t } = useLocale();
  const { can } = usePermission();
  const { uuid, status } = conversation;
  const overview = useWorkOverview();
  const query = useConversationRequest(uuid, status, overview.isSuccess);
  const link = query.data;
  const project = link?.project ?? null;
  const request = link?.request ?? null;
  const waiting = link?.waiting ?? null;
  const config = useWorkConfig({ type: "project", uuid: project?.uuid ?? "" });
  const update = useUpdateRequest(uuid);
  const unlink = useUnlinkRequest(uuid);
  const [linking, setLinking] = useState(false);
  const [confirming, setConfirming] = useState(false);
  if (!overview.isSuccess || !link) return null;
  const mayLink = can(permissions.tenant.conversations.manage);
  // The chosen item is always there, also before the settings have loaded.
  const withCurrent = (
    items: WorkConfigItem[] | undefined,
    current: WorkConfigItem | null,
  ) => items ?? (current ? [current] : []);

  return (
    <section>
      <div className="mb-2 flex items-center gap-1">
        <h3 className="text-muted-foreground text-[11px] font-semibold tracking-wide uppercase">
          {t("work.requests.fields.project")}
        </h3>
        {project && link.can_edit ? (
          <div className="ml-auto flex gap-0.5">
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-6"
              title={t("work.requests.move")}
              aria-label={t("work.requests.move")}
              onClick={() => setLinking(true)}
            >
              <FolderInput className="size-3.5" />
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="size-6"
              title={t("work.requests.unlink")}
              aria-label={t("work.requests.unlink")}
              onClick={() => setConfirming(true)}
            >
              <X className="size-3.5" />
            </Button>
          </div>
        ) : null}
      </div>
      {project && request ? (
        <div className="space-y-2">
          <Link
            href={`${routes.cms.workProject(project.uuid)}?tab=requests`}
            className="flex min-w-0 items-center gap-2 text-sm font-medium hover:underline"
          >
            <FolderKanban className="text-muted-foreground size-3.5 shrink-0" />
            <span className="truncate">{project.name}</span>
          </Link>
          <ItemSelect
            label={t("work.requests.fields.status")}
            value={request.status}
            items={withCurrent(
              config.data?.request_statuses.items,
              request.status,
            )}
            disabled={!link.can_edit || update.isPending}
            onChange={(next) => next && update.mutate({ status_uuid: next })}
          />
          <ItemSelect
            label={t("work.requests.fields.category")}
            value={request.category}
            items={withCurrent(
              config.data?.request_categories.items,
              request.category,
            )}
            empty={t("work.requests.no_category")}
            disabled={!link.can_edit || update.isPending}
            onChange={(next) => update.mutate({ category_uuid: next })}
          />
          {link.can_edit ? (
            <RequestSuggestion
              key={project.uuid}
              conversation={conversation}
              project={project.uuid}
              category={request.category}
            />
          ) : null}
          <RequestSummary conversation={uuid} project={project.uuid} />
        </div>
      ) : (
        <>
          {waiting ? (
            <div className="mb-3 space-y-2 rounded-md border p-2">
              <p className="text-xs">
                {t("work.requests.waiting.in_project", {
                  name: waiting.project.name,
                })}
              </p>
              <WaitingReason reason={waiting.reason} />
              {link.can_edit ? (
                <WaitingActions
                  conversation={uuid}
                  project={waiting.project.uuid}
                  reason={waiting.reason}
                />
              ) : null}
            </div>
          ) : null}
          <p className="text-muted-foreground text-xs">
            {t(
              link.hidden
                ? "work.requests.hidden_project"
                : "work.requests.no_project",
            )}
          </p>
          {!link.hidden && mayLink ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="mt-2"
              onClick={() => setLinking(true)}
            >
              <FolderInput className="size-4" />
              {t("work.requests.link")}
            </Button>
          ) : null}
        </>
      )}
      {linking ? (
        <LinkDialog
          conversation={uuid}
          current={project?.uuid}
          onClose={() => setLinking(false)}
        />
      ) : null}
      <ConfirmDialog
        open={confirming}
        title={t("work.requests.unlink_title")}
        description={t("work.requests.unlink_description")}
        confirmLabel={t("work.requests.unlink")}
        isPending={unlink.isPending}
        onCancel={() => setConfirming(false)}
        onConfirm={() =>
          unlink.mutate(undefined, { onSettled: () => setConfirming(false) })
        }
      />
    </section>
  );
}
