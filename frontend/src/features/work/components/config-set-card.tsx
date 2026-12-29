"use client";

import {
  closestCenter,
  DndContext,
  type DragEndEvent,
  KeyboardSensor,
  PointerSensor,
  useSensor,
  useSensors,
} from "@dnd-kit/core";
import { restrictToVerticalAxis } from "@dnd-kit/modifiers";
import {
  arrayMove,
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { GripVertical, Plus, Trash2 } from "lucide-react";
import { useId, useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { ReplacementDialog } from "@/features/work/components/replacement-dialog";
import { useSaveWorkConfig } from "@/features/work/hooks/use-config";
import {
  CONFIG_ITEMS_MAX,
  CONFIG_NAME_MAX,
  type ConfigRow,
  findProblem,
  KIND_CATEGORIES,
  newRow,
  sameRows,
  toInput,
  toRows,
} from "@/features/work/lib/config-draft";
import {
  type UnmatchedItem,
  unmatchedItems,
} from "@/features/work/lib/replacements";
import type {
  WorkConfigItem,
  WorkConfigKind,
  WorkConfigReplacement,
  WorkConfigScope,
  WorkConfigSet,
  WorkStatusCategory,
} from "@/features/work/types";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

function EditableRow({
  row,
  kind,
  radioName,
  onChange,
  onRemove,
}: {
  row: ConfigRow;
  kind: WorkConfigKind;
  radioName: string;
  onChange: (patch: Partial<ConfigRow>) => void;
  onRemove: () => void;
}) {
  const { t } = useLocale();
  const {
    attributes,
    listeners,
    setNodeRef,
    transform,
    transition,
    isDragging,
  } = useSortable({ id: row.id });
  const name = row.name || t("work.config.new_item");
  const categories = KIND_CATEGORIES[kind];

  return (
    <li
      ref={setNodeRef}
      style={{ transform: CSS.Translate.toString(transform), transition }}
      className={cn(
        "bg-card flex flex-wrap items-center gap-2 py-2",
        isDragging && "relative z-10 shadow-sm",
      )}
    >
      <button
        type="button"
        className="text-muted-foreground cursor-grab touch-none p-1"
        {...attributes}
        {...listeners}
        aria-label={t("work.config.move_named", { name })}
      >
        <GripVertical className="size-4" />
      </button>
      <input
        type="color"
        className="border-input size-8 shrink-0 cursor-pointer rounded-md border bg-transparent p-1"
        value={row.color}
        onChange={(event) => onChange({ color: event.target.value })}
        aria-label={t("work.config.color_of", { name })}
      />
      <Input
        className="h-8 min-w-32 flex-1"
        value={row.name}
        maxLength={CONFIG_NAME_MAX}
        autoFocus={!row.name}
        placeholder={t("work.config.name")}
        aria-label={t("work.config.name")}
        onChange={(event) => onChange({ name: event.target.value })}
      />
      {categories ? (
        <Select
          value={row.category ?? undefined}
          onValueChange={(next) =>
            onChange({ category: next as WorkStatusCategory })
          }
        >
          <SelectTrigger
            className="h-8 w-40"
            aria-label={t("work.config.category_of", { name })}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {categories.map((category) => (
              <SelectItem key={category} value={category}>
                {t(`work.config.categories.${category}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : null}
      {kind === "priority" ? (
        <label className="flex items-center gap-2 text-sm">
          <input
            type="radio"
            className="accent-primary"
            name={radioName}
            checked={row.is_default}
            onChange={() => onChange({ is_default: true })}
          />
          {t("work.config.default")}
        </label>
      ) : null}
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        className="text-destructive"
        aria-label={t("work.config.remove_named", { name })}
        onClick={onRemove}
      >
        <Trash2 className="size-4" />
      </Button>
    </li>
  );
}

function ReadOnlyRow({ item }: { item: WorkConfigItem }) {
  const { t } = useLocale();
  return (
    <li className="flex items-center gap-3 py-2">
      <span
        aria-hidden
        className="size-3 shrink-0 rounded-full"
        style={{ backgroundColor: item.color }}
      />
      <span className="min-w-0 flex-1 truncate text-sm font-medium">
        {item.name}
      </span>
      {item.category ? (
        <Badge variant="secondary">
          {t(`work.config.categories.${item.category}`)}
        </Badge>
      ) : null}
      {item.is_default ? (
        <Badge variant="secondary">{t("work.config.default")}</Badge>
      ) : null}
    </li>
  );
}

/**
 * One set of a scope. An inherited set is read-only until it is customized,
 * which starts from a copy of it. Give it a key with the version of the set:
 * the draft belongs to that version.
 */
export function ConfigSetCard({
  scope,
  kind,
  set,
  canManage,
  departmentName,
  parent,
}: {
  scope: WorkConfigScope;
  kind: WorkConfigKind;
  set: WorkConfigSet;
  canManage: boolean;
  /** Owner department of a project, named where its set is inherited. */
  departmentName?: string;
  /** What the scope inherits from after a reset. */
  parent?: WorkConfigScope;
}) {
  const { t } = useLocale();
  const radioName = useId();
  const save = useSaveWorkConfig(scope, kind);
  const [draft, setDraft] = useState<ConfigRow[] | null>(null);
  const [confirmReset, setConfirmReset] = useState(false);
  // A save or a reset that waits for the new places of some tasks.
  const [asking, setAsking] = useState<{
    reset: boolean;
    items: UnmatchedItem[];
  } | null>(null);
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, {
      coordinateGetter: sortableKeyboardCoordinates,
    }),
  );

  const inherited = set.source !== scope.type;
  const saved = toRows(set.items, inherited);
  const rows = draft ?? saved;
  const editing = canManage && (!inherited || draft !== null);
  // Customizing is a change by itself, also with the same items.
  const dirty = draft !== null && (inherited || !sameRows(draft, saved));
  const problem = dirty ? findProblem(kind, rows) : null;

  const submit = (reset: boolean, replacements?: WorkConfigReplacement[]) =>
    save.mutate(
      {
        body: reset ? null : { version: set.version, items: toInput(rows) },
        replacements,
      },
      {
        onError: (error) => {
          const items = unmatchedItems(error);
          setAsking(items && { reset, items });
        },
        onSuccess: () => setAsking(null),
        onSettled: () => setConfirmReset(false),
      },
    );
  const change = (id: string, patch: Partial<ConfigRow>) =>
    setDraft(
      rows.map((row) =>
        row.id === id
          ? { ...row, ...patch }
          : patch.is_default
            ? { ...row, is_default: false }
            : row,
      ),
    );
  const onDragEnd = ({ active, over }: DragEndEvent) => {
    if (!over || active.id === over.id) return;
    const index = (id: unknown) => rows.findIndex((row) => row.id === id);
    setDraft(arrayMove(rows, index(active.id), index(over.id)));
  };

  const source = inherited
    ? set.source === "department"
      ? t("work.config.inherited_department", { name: departmentName ?? "" })
      : t("work.config.inherited_organization")
    : scope.type === "organization"
      ? null
      : t(`work.config.own_${scope.type}`);

  return (
    <EntitySectionCard
      title={t(`work.config.${kind}.title`)}
      description={t(`work.config.${kind}.description`)}
      badge={rows.length}
      actions={
        !canManage ? null : inherited && !editing ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setDraft(saved)}
          >
            {t(`work.config.customize_${scope.type}`)}
          </Button>
        ) : !inherited && scope.type !== "organization" ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={save.isPending}
            onClick={() => setConfirmReset(true)}
          >
            {t("work.config.reset")}
          </Button>
        ) : null
      }
    >
      {source ? (
        <p className="text-muted-foreground mb-2 text-sm">{source}</p>
      ) : null}
      {editing ? (
        <DndContext
          sensors={sensors}
          collisionDetection={closestCenter}
          modifiers={[restrictToVerticalAxis]}
          onDragEnd={onDragEnd}
        >
          <SortableContext
            items={rows.map((row) => row.id)}
            strategy={verticalListSortingStrategy}
          >
            <ul className="divide-y">
              {rows.map((row) => (
                <EditableRow
                  key={row.id}
                  row={row}
                  kind={kind}
                  radioName={radioName}
                  onChange={(patch) => change(row.id, patch)}
                  onRemove={() =>
                    setDraft(rows.filter((other) => other.id !== row.id))
                  }
                />
              ))}
            </ul>
          </SortableContext>
        </DndContext>
      ) : (
        <ul className="divide-y">
          {set.items.map((item) => (
            <ReadOnlyRow key={item.uuid} item={item} />
          ))}
        </ul>
      )}
      {rows.length ? null : (
        <p className="text-muted-foreground py-6 text-center text-sm">
          {t(`work.config.${kind}.empty`)}
        </p>
      )}
      {editing ? (
        <div className="mt-3 flex flex-wrap items-center gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={rows.length >= CONFIG_ITEMS_MAX}
            onClick={() =>
              setDraft([...rows, newRow(kind, crypto.randomUUID())])
            }
          >
            <Plus className="size-4" />
            {t(`work.config.${kind}.add`)}
          </Button>
          <p
            role="status"
            className="text-destructive min-w-0 flex-1 text-right text-sm"
          >
            {problem ? t(`work.config.problems.${problem}`) : null}
          </p>
          {dirty ? (
            <>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={save.isPending}
                onClick={() => setDraft(null)}
              >
                {t("work.config.discard")}
              </Button>
              <Button
                type="button"
                size="sm"
                disabled={Boolean(problem) || save.isPending}
                onClick={() => submit(false)}
              >
                {t("work.projects.actions.save")}
              </Button>
            </>
          ) : null}
        </div>
      ) : null}
      <ConfirmDialog
        open={confirmReset}
        title={t("work.config.reset_title")}
        description={t(`work.config.reset_description_${scope.type}`)}
        confirmLabel={t("work.config.reset")}
        variant="destructive"
        isPending={save.isPending}
        onCancel={() => setConfirmReset(false)}
        onConfirm={() => submit(true)}
      />
      {asking ? (
        <ReplacementDialog
          items={asking.items}
          names={
            asking.reset ? undefined : toInput(rows).map((row) => row.name)
          }
          scope={asking.reset ? parent : undefined}
          isPending={save.isPending}
          onCancel={() => setAsking(null)}
          onSubmit={(replacements) => submit(asking.reset, replacements)}
        />
      ) : null}
    </EntitySectionCard>
  );
}
