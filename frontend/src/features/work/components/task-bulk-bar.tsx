"use client";

import { ChevronDown } from "lucide-react";
import { useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Button } from "@/components/ui/button";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import { ItemChip } from "@/features/work/components/task-parts";
import { useBulkTasks } from "@/features/work/hooks/use-task-list";
import { bulkReasonKey } from "@/features/work/lib/task-errors";
import type {
  WorkConfigItem,
  WorkTask,
  WorkTaskBulkInput,
  WorkTaskBulkResult,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

type Change = Omit<WorkTaskBulkInput, "task_uuids" | "ignore_blockers">;

function Pick({
  label,
  options,
  disabled,
  onPick,
}: {
  label: string;
  options: { value: string; label: string; item?: WorkConfigItem }[];
  disabled: boolean;
  onPick: (value: string) => void;
}) {
  const { t } = useLocale();
  const [open, setOpen] = useState(false);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <Button
          type="button"
          size="sm"
          variant="secondary"
          className="h-9"
          disabled={disabled}
        >
          {label}
          <ChevronDown className="size-3.5 opacity-70" />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-56 p-0" align="start">
        <Command>
          <CommandInput placeholder={label} />
          <CommandList>
            <CommandEmpty>{t("table.faceted_empty")}</CommandEmpty>
            <CommandGroup>
              {options.map((option) => (
                <CommandItem
                  key={option.value}
                  value={`${option.label} ${option.value}`}
                  onSelect={() => {
                    setOpen(false);
                    onPick(option.value);
                  }}
                >
                  {option.item ? (
                    <ItemChip item={option.item} />
                  ) : (
                    <span className="truncate">{option.label}</span>
                  )}
                </CommandItem>
              ))}
            </CommandGroup>
          </CommandList>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

const itemOptions = (items: WorkConfigItem[]) =>
  items.map((item) => ({ value: item.uuid, label: item.name, item }));

const NONE = "none";

/** Gives the selected tasks the same status, priority or assignee (TMS-26). */
export function TaskBulkBar({
  project,
  tasks,
  statuses,
  priorities,
  people,
  onDone,
}: {
  project: string;
  /** The selected tasks. */
  tasks: WorkTask[];
  statuses: WorkConfigItem[];
  priorities: WorkConfigItem[];
  people: { value: string; label: string }[];
  onDone: () => void;
}) {
  const { t } = useLocale();
  const bulk = useBulkTasks(project);
  const [blocked, setBlocked] = useState<{
    change: Change;
    tasks: WorkTask[];
  } | null>(null);

  const run = async (change: Change, on: WorkTask[], ignore = false) => {
    let result: WorkTaskBulkResult;
    try {
      // Awaited: with a filter the changed tasks leave the list, and this bar
      // with them, before callbacks of `mutate` would run.
      result = await bulk.mutateAsync({
        ...change,
        task_uuids: on.map((task) => task.uuid),
        ignore_blockers: ignore || undefined,
      });
    } catch {
      setBlocked(null); // the hook has shown the error
      return;
    }
    const { updated, failed } = result;
    const failedWith = (code: string) =>
      on.filter((task) =>
        failed.some((f) => f.uuid === task.uuid && f.code === code),
      );
    if (updated) {
      appToast.success(t("work.tasks.bulk.done", { count: updated }));
    } else if (!failed.length) {
      appToast.success(t("work.tasks.bulk.unchanged"));
    }
    for (const code of new Set(failed.map((f) => f.code))) {
      if (code === "WORK_TASK_BLOCKED") continue;
      appToast.error(t(bulkReasonKey(code)), {
        description: failedWith(code)
          .map((task) => task.code)
          .join(", "),
      });
    }
    const waiting = failedWith("WORK_TASK_BLOCKED");
    setBlocked(waiting.length ? { change, tasks: waiting } : null);
    if (!waiting.length) onDone();
  };
  const pick = (change: Change) => void run(change, tasks);

  return (
    <>
      <div
        role="group"
        aria-label={t("work.tasks.bulk.label")}
        className="flex flex-wrap items-center gap-2"
      >
        <Pick
          label={t("work.tasks.bulk.status")}
          options={itemOptions(statuses)}
          disabled={bulk.isPending}
          onPick={(uuid) => pick({ status_uuid: uuid })}
        />
        <Pick
          label={t("work.tasks.bulk.priority")}
          options={itemOptions(priorities)}
          disabled={bulk.isPending}
          onPick={(uuid) => pick({ priority_uuid: uuid })}
        />
        <Pick
          label={t("work.tasks.bulk.assignee")}
          options={[
            { value: NONE, label: t("work.tasks.unassigned") },
            ...people,
          ]}
          disabled={bulk.isPending}
          onPick={(uuid) =>
            pick({ assignee_uuid: uuid === NONE ? null : uuid })
          }
        />
      </div>
      <ConfirmDialog
        open={Boolean(blocked)}
        title={t("work.tasks.bulk.blocked_title")}
        description={t("work.tasks.bulk.blocked_description", {
          tasks: blocked?.tasks.map((task) => task.code).join(", ") ?? "",
        })}
        confirmLabel={t("work.tasks.actions.continue_anyway")}
        isPending={bulk.isPending}
        onCancel={() => {
          setBlocked(null);
          onDone();
        }}
        onConfirm={() => {
          if (blocked) void run(blocked.change, blocked.tasks, true);
        }}
      />
    </>
  );
}
