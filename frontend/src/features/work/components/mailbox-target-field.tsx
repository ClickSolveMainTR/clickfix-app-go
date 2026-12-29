"use client";

import { useCallback } from "react";

import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useDepartmentOptions } from "@/features/departments/hooks/use-departments";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { useMailbox } from "@/features/work/hooks/use-mailboxes";
import { useWorkOverview } from "@/features/work/hooks/use-work";
import { projectsService } from "@/features/work/services/projects.service";
import type { WorkMailbox } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const KINDS = ["inbox", "project", "department"] as const;

/** `uuid` is empty until a project or department is chosen. */
export type MailboxTarget = { kind: (typeof KINDS)[number]; uuid: string };

function targetOf({ project, department }: WorkMailbox): MailboxTarget {
  if (project) return { kind: "project", uuid: project.uuid };
  if (department) return { kind: "department", uuid: department.uuid };
  return { kind: "inbox", uuid: "" };
}

/**
 * Where new mail of an e-mail channel goes (TMS-48): a project, a department or
 * just the inbox. `value` is null until the user changes it. Only with the work
 * management module.
 */
export function MailboxTargetField({
  channel,
  value,
  onChange,
}: {
  channel: string;
  value: MailboxTarget | null;
  onChange: (target: MailboxTarget) => void;
}) {
  const { t } = useLocale();
  const slug = useActiveOrganization().active?.slug ?? "";
  const overview = useWorkOverview();
  const query = useMailbox(channel, overview.isSuccess);
  const departments = useDepartmentOptions().options;
  const search = useCallback(
    async (q: string) => {
      const page = await projectsService.list(slug, {
        limit: 20,
        offset: 0,
        q: q || undefined,
      });
      return page.items.map((project) => ({
        value: project.uuid,
        label: `${project.key} · ${project.name}`,
        description: project.owner_department.name,
      }));
    },
    [slug],
  );
  if (!overview.isSuccess) return null;
  if (query.isError) {
    return (
      <p role="alert" className="text-destructive text-sm">
        {t("work.mailboxes.load_failed")}
      </p>
    );
  }
  if (!query.data) return null;
  const { project, department, hidden } = query.data;
  if (hidden) {
    return (
      <div className="space-y-1">
        <p className="text-sm font-medium">{t("work.mailboxes.target")}</p>
        <p className="text-muted-foreground text-xs">
          {t("work.mailboxes.hidden")}
        </p>
      </div>
    );
  }
  const target = value ?? targetOf(query.data);
  return (
    <div className="space-y-2">
      <Label htmlFor="mailbox-kind">{t("work.mailboxes.target")}</Label>
      <Select
        value={target.kind}
        onValueChange={(kind) =>
          onChange({ kind: kind as MailboxTarget["kind"], uuid: "" })
        }
      >
        <SelectTrigger id="mailbox-kind" className="w-full">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {KINDS.map((kind) => (
            <SelectItem key={kind} value={kind}>
              {t(`work.mailboxes.kinds.${kind}`)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {target.kind === "project" ? (
        <AsyncCombobox
          key="project"
          value={target.uuid}
          onValueChange={(uuid) => onChange({ kind: "project", uuid })}
          loadOptions={search}
          initialOptions={
            project
              ? [
                  {
                    value: project.uuid,
                    label: `${project.key} · ${project.name}`,
                  },
                ]
              : undefined
          }
          placeholder={t("work.mailboxes.choose_project")}
        />
      ) : null}
      {target.kind === "department" ? (
        <AsyncCombobox
          key="department"
          value={target.uuid}
          onValueChange={(uuid) => onChange({ kind: "department", uuid })}
          options={departments}
          initialOptions={
            department
              ? [{ value: department.uuid, label: department.name }]
              : undefined
          }
          placeholder={t("work.mailboxes.choose_department")}
        />
      ) : null}
      <p className="text-muted-foreground text-xs">
        {t(`work.mailboxes.hints.${target.kind}`)}
      </p>
    </div>
  );
}
