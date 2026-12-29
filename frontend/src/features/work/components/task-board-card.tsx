"use client";

import { useDraggable } from "@dnd-kit/core";
import { ArrowRightLeft, ListTree, Lock } from "lucide-react";
import Link from "next/link";

import { Avatar, AvatarFallback } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { routes } from "@/config/routes";
import { userFullName, userInitials } from "@/features/users/lib/user-display";
import { DueDate, ItemChip } from "@/features/work/components/task-parts";
import type { WorkConfigItem, WorkTask } from "@/features/work/types";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

const LABELS_SHOWN = 3;

/** What a card shows, also while it is dragged. */
export function TaskCardBody({
  task,
  title,
  menu,
}: {
  task: WorkTask;
  title: React.ReactNode;
  menu?: React.ReactNode;
}) {
  const { t } = useLocale();
  const hiddenLabels = task.labels.slice(LABELS_SHOWN);
  return (
    <>
      <div className="flex min-h-7 items-center gap-1.5">
        <span className="text-muted-foreground text-xs tabular-nums">
          {task.code}
        </span>
        {task.open_blockers ? (
          <Lock
            role="img"
            aria-label={t("work.tasks.list.blocked")}
            className="text-muted-foreground size-3.5 shrink-0"
          />
        ) : null}
        <span className="ms-auto">{menu}</span>
      </div>
      <p className="line-clamp-3 text-sm font-medium wrap-break-word">
        {title}
      </p>
      {task.parent ? (
        <p className="text-muted-foreground mt-0.5 truncate text-xs">
          {task.parent.code} {task.parent.title}
        </p>
      ) : null}
      {task.labels.length ? (
        <div className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1">
          {task.labels.slice(0, LABELS_SHOWN).map((label) => (
            <ItemChip key={label.uuid} item={label} />
          ))}
          {hiddenLabels.length ? (
            <span className="text-muted-foreground text-xs">
              <span aria-hidden>+{hiddenLabels.length}</span>
              <span className="sr-only">
                {t("work.tasks.board.more_labels", {
                  labels: hiddenLabels.map((label) => label.name).join(", "),
                })}
              </span>
            </span>
          ) : null}
        </div>
      ) : null}
      <div className="mt-2 flex min-h-6 items-center gap-x-3 gap-y-1">
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1 text-xs">
          <ItemChip item={task.priority} />
          {task.due_date ? <DueDate task={task} /> : null}
          {task.subtasks ? (
            <span className="text-muted-foreground inline-flex items-center gap-1">
              <ListTree aria-hidden className="size-3.5" />
              <span aria-hidden>{task.subtasks}</span>
              <span className="sr-only">
                {t("work.tasks.board.subtasks", { count: task.subtasks })}
              </span>
            </span>
          ) : null}
          {task.story_points === null ? null : (
            <Badge variant="secondary" className="tabular-nums">
              <span aria-hidden>{task.story_points}</span>
              <span className="sr-only">
                {t("work.tasks.board.points", { count: task.story_points })}
              </span>
            </Badge>
          )}
        </div>
        {task.assignee ? (
          <Avatar
            className="size-6 shrink-0"
            title={userFullName(task.assignee)}
          >
            <AvatarFallback className="text-[10px]">
              <span aria-hidden>{userInitials(task.assignee)}</span>
              <span className="sr-only">{userFullName(task.assignee)}</span>
            </AvatarFallback>
          </Avatar>
        ) : null}
      </div>
    </>
  );
}

const stop = (event: React.SyntheticEvent) => event.stopPropagation();

/**
 * A card of the board. The whole card is dragged and opens the task; the menu
 * does the same as dragging for keyboards and screen readers.
 */
export function TaskCard({
  task,
  statuses,
  canMove,
  isMoving,
  onMove,
}: {
  task: WorkTask;
  statuses: WorkConfigItem[];
  canMove: boolean;
  /** Its change is being saved. */
  isMoving: boolean;
  onMove: (task: WorkTask, to: WorkConfigItem) => void;
}) {
  const { t } = useLocale();
  const draggable = canMove && !isMoving;
  const { setNodeRef, listeners, isDragging } = useDraggable({
    id: task.uuid,
    data: { task },
    disabled: !draggable,
  });

  return (
    <li
      ref={setNodeRef}
      {...listeners}
      aria-busy={isMoving || undefined}
      className={cn(
        "bg-card hover:border-ring/50 has-[a:focus-visible]:ring-ring relative rounded-lg border p-3 pt-2 shadow-xs has-[a:focus-visible]:ring-2",
        draggable &&
          "cursor-grab touch-manipulation select-none [-webkit-touch-callout:none]",
        isDragging && "opacity-40",
        isMoving && "opacity-70",
      )}
    >
      <TaskCardBody
        task={task}
        title={
          <Link
            href={routes.cms.workTask(task.uuid)}
            draggable={false}
            // The link covers the card, the menu lies above it.
            className="outline-none after:absolute after:inset-0 after:rounded-lg"
          >
            {task.title}
          </Link>
        }
        menu={
          canMove ? (
            // The menu is no place to start dragging.
            <span
              className="relative z-10"
              onMouseDown={stop}
              onTouchStart={stop}
            >
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    className="text-muted-foreground size-7"
                    disabled={isMoving}
                    aria-label={t("work.tasks.board.move", { code: task.code })}
                  >
                    <ArrowRightLeft className="size-3.5" />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="max-w-64">
                  <DropdownMenuLabel>
                    {t("work.tasks.fields.status")}
                  </DropdownMenuLabel>
                  <DropdownMenuRadioGroup
                    value={task.status.uuid}
                    onValueChange={(uuid) => {
                      const to = statuses.find((item) => item.uuid === uuid);
                      if (to) onMove(task, to);
                    }}
                  >
                    {statuses.map((status) => (
                      <DropdownMenuRadioItem
                        key={status.uuid}
                        value={status.uuid}
                      >
                        <ItemChip item={status} />
                      </DropdownMenuRadioItem>
                    ))}
                  </DropdownMenuRadioGroup>
                </DropdownMenuContent>
              </DropdownMenu>
            </span>
          ) : null
        }
      />
    </li>
  );
}
