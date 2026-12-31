"use client";

import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { MessageSquareText, Plus, Trash2, Zap } from "lucide-react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntityTable } from "@/components/entity";
import { PageHeader } from "@/components/layout/page-header";
import { createColumn } from "@/components/tables";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { TemplateVariableChips } from "@/features/custom-fields";
import { useLocale } from "@/providers/locale-provider";

import {
  useCannedMutations,
  useCannedResponses,
  useMacroMutations,
  useMacros,
  useMacrosScope,
} from "../hooks/use-macros";
import type { Canned, Macro, MacroAction } from "../services/macros.service";

const EMPTY_CANNED: Canned[] = [];
const EMPTY_MACROS: Macro[] = [];

const VARIABLES = [
  "{{contact.first_name}}",
  "{{contact.name}}",
  "{{contact.email}}",
  "{{company.name}}",
  "{{agent.first_name}}",
  "{{agent.name}}",
  "{{conversation.number}}",
];

/** Turkish letters have a plain form; without it "Şifre" would lose its Ş. */
const PLAIN: Record<string, string> = {
  ç: "c",
  Ç: "c",
  ğ: "g",
  Ğ: "g",
  ı: "i",
  İ: "i",
  ö: "o",
  Ö: "o",
  ş: "s",
  Ş: "s",
  ü: "u",
  Ü: "u",
};

function toShortcut(value: string) {
  return value
    .replace(/[çÇğĞıİöÖşŞüÜ]/g, (c) => PLAIN[c])
    .toLowerCase()
    .replace(/\s+/g, "-")
    .replace(/[^a-z0-9_-]/g, "");
}

/** Canned responses and macros (CF-48). */
export function RepliesPage() {
  const { t } = useLocale();
  const scope = useMacrosScope();
  if (!scope.canRead) {
    return (
      <p className="text-muted-foreground p-8 text-sm">
        {t("macros.no_permission")}
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-6">
      <PageHeader
        title={t("macros.title")}
        description={t("macros.description")}
      />
      <Tabs defaultValue="canned">
        <TabsList>
          <TabsTrigger value="canned">
            <MessageSquareText className="size-4" />
            {t("macros.tabs.canned")}
          </TabsTrigger>
          <TabsTrigger value="macros">
            <Zap className="size-4" />
            {t("macros.tabs.macros")}
          </TabsTrigger>
        </TabsList>
        <TabsContent value="canned" className="mt-4">
          <CannedList />
        </TabsContent>
        <TabsContent value="macros" className="mt-4">
          <MacroList />
        </TabsContent>
      </Tabs>
    </div>
  );
}

function ScopeBadge({ scope }: { scope: string }) {
  const { t } = useLocale();
  return (
    <span className="bg-muted text-muted-foreground rounded px-1.5 py-0.5 text-[10px] font-medium tracking-wide uppercase">
      {t(`macros.scope.${scope}`)}
    </span>
  );
}

/** The lists come whole from the API: search, sort and paging run here. */
const CLIENT_MODE = { filtering: false, sorting: false, pagination: false };

function CannedList() {
  const { t } = useLocale();
  const scope = useMacrosScope();
  const list = useCannedResponses();
  const [editing, setEditing] = useState<Canned | "new" | null>(null);
  const canWrite = scope.canWrite;

  const columns = useMemo(
    () =>
      [
        createColumn<Canned>({
          accessorKey: "shortcut",
          labelKey: "macros.fields.shortcut",
          cell: ({ row }) => (
            <span className="text-muted-foreground font-mono text-xs">
              /{row.original.shortcut}
            </span>
          ),
        }),
        createColumn<Canned>({
          accessorKey: "title",
          labelKey: "macros.fields.title",
          gridPrimary: true,
          enableHiding: false,
          cell: ({ row }) => (
            <span className="font-medium">{row.original.title}</span>
          ),
        }),
        createColumn<Canned>({
          accessorKey: "scope",
          labelKey: "macros.columns.scope",
          searchable: false,
          cell: ({ row }) => <ScopeBadge scope={row.original.scope} />,
        }),
        createColumn<Canned>({
          accessorKey: "content",
          labelKey: "macros.fields.content",
          enableSorting: false,
          cell: ({ row }) => (
            <span className="text-muted-foreground line-clamp-2 max-w-md text-sm">
              {row.original.content}
            </span>
          ),
        }),
        createColumn<Canned>({
          accessorKey: "usage_count",
          labelKey: "macros.columns.usage",
          searchable: false,
          meta: {
            headerClassName: "text-right",
            cellClassName: "text-right tabular-nums",
          },
        }),
      ] as ColumnDef<Canned, unknown>[],
    [],
  );

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-2">
        <p className="text-muted-foreground text-sm">
          {t("macros.canned_hint")}
        </p>
        <Button size="sm" onClick={() => setEditing("new")}>
          <Plus className="size-4" />
          {t("macros.new_canned")}
        </Button>
      </div>
      <EntityTable
        columns={columns}
        data={list.data ?? EMPTY_CANNED}
        getRowId={(row) => row.uuid}
        // Only the owner, or someone who can manage shared ones, may edit.
        onRowClick={(row) => {
          if (row.mine || canWrite) setEditing(row);
        }}
        isLoading={list.isLoading}
        isError={list.isError}
        onRetry={() => void list.refetch()}
        emptyDescription={t("macros.empty_canned")}
        manual={CLIENT_MODE}
        initialState={{ pagination: { pageIndex: 0, pageSize: 20 } }}
        features={{
          persistKey: "tenant-canned-responses-v1",
          columnFilters: false,
          rowSelection: false,
        }}
      />
      {editing && (
        <CannedDialog
          key={editing === "new" ? "new" : editing.uuid}
          item={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  );
}

function CannedDialog({
  item,
  onClose,
}: {
  item: Canned | null;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const scope = useMacrosScope();
  const m = useCannedMutations();
  const [deleting, setDeleting] = useState(false);
  const [form, setForm] = useState({
    title: item?.title ?? "",
    shortcut: item?.shortcut ?? "",
    category: item?.category ?? "",
    content: item?.content ?? "",
    scope: (item?.scope ?? "personal") as "personal" | "organization",
  });
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {item ? item.title : t("macros.new_canned")}
          </DialogTitle>
          <DialogDescription>
            {t("macros.canned_form_description")}
          </DialogDescription>
        </DialogHeader>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            const done = { onSuccess: onClose };
            if (item) m.update.mutate({ uuid: item.uuid, body: form }, done);
            else m.create.mutate(form, done);
          }}
        >
          <div className="grid grid-cols-[1fr_9rem] gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor="cr-title">{t("macros.fields.title")}</Label>
              <Input
                id="cr-title"
                value={form.title}
                onChange={(e) =>
                  setForm((f) => ({ ...f, title: e.target.value }))
                }
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="cr-shortcut">{t("macros.fields.shortcut")}</Label>
              <Input
                id="cr-shortcut"
                value={form.shortcut}
                placeholder="iade"
                onChange={(e) =>
                  setForm((f) => ({
                    ...f,
                    shortcut: toShortcut(e.target.value),
                  }))
                }
              />
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="cr-content">{t("macros.fields.content")}</Label>
            <Textarea
              id="cr-content"
              rows={6}
              value={form.content}
              onChange={(e) =>
                setForm((f) => ({ ...f, content: e.target.value }))
              }
            />
            <div className="flex flex-wrap gap-1">
              {VARIABLES.map((v) => (
                <button
                  type="button"
                  key={v}
                  className="bg-muted hover:bg-muted/70 rounded px-1.5 py-0.5 font-mono text-[11px]"
                  onClick={() =>
                    setForm((f) => ({ ...f, content: f.content + v }))
                  }
                >
                  {v}
                </button>
              ))}
            </div>
            <TemplateVariableChips
              audience="agent"
              onPick={(v) => setForm((f) => ({ ...f, content: f.content + v }))}
            />
          </div>
          {!item && scope.canWrite && (
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={form.scope === "organization"}
                onChange={(e) =>
                  setForm((f) => ({
                    ...f,
                    scope: e.target.checked ? "organization" : "personal",
                  }))
                }
              />
              {t("macros.share_org")}
            </label>
          )}
          <DialogFooter className="sm:items-center">
            {item && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="text-destructive"
                onClick={() => setDeleting(true)}
              >
                <Trash2 className="size-4" />
                {t("macros.delete")}
              </Button>
            )}
            <Button
              type="submit"
              className="ml-auto"
              disabled={
                !form.title ||
                !form.shortcut ||
                !form.content ||
                m.create.isPending ||
                m.update.isPending
              }
            >
              {t("macros.save")}
            </Button>
          </DialogFooter>
        </form>
        {item && (
          <ConfirmDialog
            open={deleting}
            title={t("macros.delete_title")}
            description={t("macros.delete_description")}
            variant="destructive"
            isPending={m.remove.isPending}
            onCancel={() => setDeleting(false)}
            onConfirm={() => m.remove.mutate(item.uuid, { onSuccess: onClose })}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

const ACTION_TYPES = [
  "reply",
  "note",
  "status",
  "priority",
  "assign",
  "tag",
  "untag",
] as const;
const STATUS_VALUES = ["open", "pending", "resolved", "closed"];
const PRIORITY_VALUES = ["low", "normal", "high", "urgent"];

function MacroActions({ actions }: { actions: MacroAction[] }) {
  const { t } = useLocale();
  // Stored values are codes ("urgent", "me"); tag names are shown as typed.
  const label = (a: MacroAction) => {
    if (a.type === "status") return t(`inbox.status.${a.value}`);
    if (a.type === "priority") return t(`inbox.priority.${a.value}`);
    if (a.type === "assign") {
      return a.value === "me" ? t("macros.assign_me") : t("macros.unassign");
    }
    return a.value;
  };
  return (
    <span className="flex flex-wrap gap-1">
      {actions.map((a, i) => (
        <span key={i} className="bg-muted rounded px-1.5 py-0.5 text-[11px]">
          {t(`macros.actions.${a.type}`)}
          {a.type !== "reply" &&
          a.type !== "note" &&
          (a.value || a.type === "assign")
            ? `: ${label(a)}`
            : ""}
        </span>
      ))}
    </span>
  );
}

/** Card of the grid view; the table core draws the border and padding. */
function MacroCard({ macro: m }: { macro: Macro }) {
  const { t } = useLocale();
  return (
    <div className="flex flex-col gap-2 text-left">
      <span className="flex items-center gap-2">
        <Zap className="size-4 text-amber-500" />
        <span className="font-medium">{m.name}</span>
        <ScopeBadge scope={m.scope} />
      </span>
      <MacroActions actions={m.actions} />
      <span className="text-muted-foreground text-xs">
        {t("macros.used", { count: m.usage_count })}
      </span>
    </div>
  );
}

function MacroList() {
  const { t } = useLocale();
  const scope = useMacrosScope();
  const list = useMacros();
  const [editing, setEditing] = useState<Macro | "new" | null>(null);
  const canWrite = scope.canWrite;

  const columns = useMemo(
    () =>
      [
        createColumn<Macro>({
          accessorKey: "name",
          labelKey: "macros.fields.name",
          gridPrimary: true,
          enableHiding: false,
          cell: ({ row }) => (
            <span className="flex items-center gap-2 font-medium">
              <Zap className="size-4 shrink-0 text-amber-500" />
              {row.original.name}
            </span>
          ),
        }),
        createColumn<Macro>({
          accessorKey: "scope",
          labelKey: "macros.columns.scope",
          searchable: false,
          cell: ({ row }) => <ScopeBadge scope={row.original.scope} />,
        }),
        createColumn<Macro>({
          id: "actions_summary",
          accessorFn: (row) => row.actions.map((a) => a.type).join(" "),
          labelKey: "macros.fields.actions",
          enableSorting: false,
          // The raw action types ("reply status") are not what the user sees.
          searchable: false,
          cell: ({ row }) => <MacroActions actions={row.original.actions} />,
        }),
        createColumn<Macro>({
          accessorKey: "usage_count",
          labelKey: "macros.columns.usage",
          searchable: false,
          meta: {
            headerClassName: "text-right",
            cellClassName: "text-right tabular-nums",
          },
        }),
      ] as ColumnDef<Macro, unknown>[],
    [],
  );

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-2">
        <p className="text-muted-foreground text-sm">
          {t("macros.macros_hint")}
        </p>
        <Button size="sm" onClick={() => setEditing("new")}>
          <Plus className="size-4" />
          {t("macros.new_macro")}
        </Button>
      </div>
      <EntityTable
        columns={columns}
        data={list.data ?? EMPTY_MACROS}
        getRowId={(row) => row.uuid}
        // Only the owner, or someone who can manage shared ones, may edit.
        onRowClick={(row) => {
          if (row.mine || canWrite) setEditing(row);
        }}
        renderGridItem={(row) => <MacroCard macro={row} />}
        isLoading={list.isLoading}
        isError={list.isError}
        onRetry={() => void list.refetch()}
        emptyDescription={t("macros.empty_macros")}
        manual={CLIENT_MODE}
        initialState={{
          viewMode: "grid",
          pagination: { pageIndex: 0, pageSize: 20 },
        }}
        features={{
          persistKey: "tenant-macros-v1",
          columnFilters: false,
          rowSelection: false,
        }}
      />
      {editing && (
        <MacroDialog
          key={editing === "new" ? "new" : editing.uuid}
          item={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
        />
      )}
    </div>
  );
}

function MacroDialog({
  item,
  onClose,
}: {
  item: Macro | null;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const scope = useMacrosScope();
  const m = useMacroMutations();
  const [deleting, setDeleting] = useState(false);
  const [name, setName] = useState(item?.name ?? "");
  const [shared, setShared] = useState(
    item ? item.scope === "organization" : false,
  );
  const [actions, setActions] = useState<MacroAction[]>(
    item?.actions ?? [{ type: "reply", value: "" }],
  );
  const set = (i: number, patch: Partial<MacroAction>) =>
    setActions((a) => a.map((x, j) => (j === i ? { ...x, ...patch } : x)));
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>{item ? item.name : t("macros.new_macro")}</DialogTitle>
          <DialogDescription>
            {t("macros.macro_form_description")}
          </DialogDescription>
        </DialogHeader>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            const body = {
              name,
              actions,
              scope: shared ? ("organization" as const) : ("personal" as const),
            };
            const done = { onSuccess: onClose };
            if (item) m.update.mutate({ uuid: item.uuid, body }, done);
            else m.create.mutate(body, done);
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="mc-name">{t("macros.fields.name")}</Label>
            <Input
              id="mc-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div className="grid gap-2">
            <Label>{t("macros.fields.actions")}</Label>
            {actions.map((a, i) => (
              <div key={i} className="flex items-start gap-2">
                <select
                  aria-label={t("macros.fields.action_type")}
                  value={a.type}
                  onChange={(e) =>
                    set(i, {
                      type: e.target.value as MacroAction["type"],
                      value: "",
                    })
                  }
                  className="bg-background h-9 rounded-md border px-2 text-sm"
                >
                  {ACTION_TYPES.map((type) => (
                    <option key={type} value={type}>
                      {t(`macros.actions.${type}`)}
                    </option>
                  ))}
                </select>
                {a.type === "status" || a.type === "priority" ? (
                  <select
                    aria-label={t("macros.fields.action_value")}
                    value={a.value}
                    onChange={(e) => set(i, { value: e.target.value })}
                    className="bg-background h-9 flex-1 rounded-md border px-2 text-sm"
                  >
                    <option value="">—</option>
                    {(a.type === "status"
                      ? STATUS_VALUES
                      : PRIORITY_VALUES
                    ).map((v) => (
                      <option key={v} value={v}>
                        {t(
                          a.type === "status"
                            ? `inbox.status.${v}`
                            : `inbox.priority.${v}`,
                        )}
                      </option>
                    ))}
                  </select>
                ) : a.type === "assign" ? (
                  <select
                    aria-label={t("macros.fields.action_value")}
                    value={a.value}
                    onChange={(e) => set(i, { value: e.target.value })}
                    className="bg-background h-9 flex-1 rounded-md border px-2 text-sm"
                  >
                    <option value="me">{t("macros.assign_me")}</option>
                    <option value="">{t("macros.unassign")}</option>
                  </select>
                ) : a.type === "reply" || a.type === "note" ? (
                  <Textarea
                    rows={2}
                    className="flex-1"
                    value={a.value}
                    onChange={(e) => set(i, { value: e.target.value })}
                  />
                ) : (
                  <Input
                    className="flex-1"
                    value={a.value}
                    placeholder={t("macros.tag_name")}
                    onChange={(e) => set(i, { value: e.target.value })}
                  />
                )}
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  aria-label={t("macros.remove_action")}
                  onClick={() => setActions((x) => x.filter((_, j) => j !== i))}
                >
                  <Trash2 className="size-4" />
                </Button>
              </div>
            ))}
            {actions.length < 10 && (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="justify-self-start"
                onClick={() =>
                  setActions((x) => [
                    ...x,
                    { type: "status", value: "resolved" },
                  ])
                }
              >
                <Plus className="size-4" />
                {t("macros.add_action")}
              </Button>
            )}
          </div>
          {scope.canWrite && (
            <label className="flex items-center gap-2 text-sm">
              <input
                type="checkbox"
                checked={shared}
                disabled={Boolean(item)}
                onChange={(e) => setShared(e.target.checked)}
              />
              {t("macros.share_org")}
            </label>
          )}
          <DialogFooter className="sm:items-center">
            {item && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="text-destructive"
                onClick={() => setDeleting(true)}
              >
                <Trash2 className="size-4" />
                {t("macros.delete")}
              </Button>
            )}
            <Button
              type="submit"
              className="ml-auto"
              disabled={
                !name.trim() ||
                actions.length === 0 ||
                // Only "assign" may be empty: that unassigns.
                actions.some((a) => a.type !== "assign" && !a.value.trim()) ||
                m.create.isPending ||
                m.update.isPending
              }
            >
              {t("macros.save")}
            </Button>
          </DialogFooter>
        </form>
        {item && (
          <ConfirmDialog
            open={deleting}
            title={t("macros.delete_title")}
            description={t("macros.delete_description")}
            variant="destructive"
            isPending={m.remove.isPending}
            onCancel={() => setDeleting(false)}
            onConfirm={() => m.remove.mutate(item.uuid, { onSuccess: onClose })}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}
