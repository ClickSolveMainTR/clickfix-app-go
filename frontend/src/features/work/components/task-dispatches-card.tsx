"use client";

import { X } from "lucide-react";
import { useState } from "react";

import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
import { useDepartmentOptions } from "@/features/departments";
import { useTaskMutation } from "@/features/work/hooks/use-tasks";
import { tasksService } from "@/features/work/services/tasks.service";
import type { WorkProjectDetail, WorkTaskDetail } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** Other departments that work on this one task (TMS-61). */
export function TaskDispatchesCard({
  task,
  project,
}: {
  task: WorkTaskDetail;
  project?: WorkProjectDetail;
}) {
  const { t } = useLocale();
  const { options } = useDepartmentOptions();
  const change = useTaskMutation(
    (slug, input: { department: string; add: boolean }) =>
      input.add
        ? tasksService.dispatch(slug, task.uuid, input.department)
        : tasksService.withdraw(slug, task.uuid, input.department),
  );
  const [withdrawing, setWithdrawing] = useState<{
    uuid: string;
    name: string;
  } | null>(null);
  if (!task.can_dispatch && !task.dispatches.length) return null;
  // A temporary manager may take a dispatch back but not make one.
  const canWithdraw =
    task.can_dispatch || Boolean(task.can_edit && project?.can_manage_members);
  const taken = new Set(task.dispatches.map((d) => d.department.uuid));
  if (project) taken.add(project.owner_department.uuid);

  return (
    <EntitySectionCard
      title={t("work.tasks.dispatches_title")}
      description={t("work.tasks.dispatches_description")}
      contentClassName="space-y-3"
    >
      {task.dispatches.length ? (
        <ul className="space-y-1">
          {task.dispatches.map(({ department }) => (
            <li
              key={department.uuid}
              className="flex items-center justify-between gap-2 text-sm"
            >
              <span className="truncate">{department.name}</span>
              {canWithdraw ? (
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  className="size-7 shrink-0"
                  disabled={change.isPending}
                  aria-label={t("work.tasks.actions.withdraw", {
                    name: department.name,
                  })}
                  onClick={() => setWithdrawing(department)}
                >
                  <X className="size-4" />
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {task.can_dispatch ? (
        <AsyncCombobox
          key={task.dispatches.length}
          options={options.filter((option) => !taken.has(option.value))}
          placeholder={t("work.tasks.actions.dispatch")}
          disabled={change.isPending}
          onValueChange={(department) => {
            if (department) change.mutate({ department, add: true });
          }}
        />
      ) : null}
      <ConfirmDialog
        open={Boolean(withdrawing)}
        title={t("work.tasks.withdraw_title", {
          name: withdrawing?.name ?? "",
        })}
        description={t("work.tasks.withdraw_description")}
        confirmLabel={t("work.tasks.withdraw_confirm")}
        variant="destructive"
        isPending={change.isPending}
        onCancel={() => setWithdrawing(null)}
        onConfirm={() => {
          if (!withdrawing) return;
          change.mutate(
            { department: withdrawing.uuid, add: false },
            {
              onSuccess: () =>
                appToast.success(t("work.tasks.toast.withdrawn")),
              onSettled: () => setWithdrawing(null),
            },
          );
        }}
      />
    </EntitySectionCard>
  );
}
