"use client";

import {
  DndContext,
  DragOverlay,
  MouseSensor,
  TouchSensor,
  useDroppable,
  useSensor,
  useSensors,
  type CollisionDetection,
  type DragEndEvent,
} from "@dnd-kit/core";
import { useRef, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Skeleton } from "@/components/ui/skeleton";
import {
  TaskCard,
  TaskCardBody,
} from "@/features/work/components/task-board-card";
import { ItemChip, PagedList } from "@/features/work/components/task-parts";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import {
  useBoardColumn,
  useMoveTask,
} from "@/features/work/hooks/use-task-list";
import { isBlocked } from "@/features/work/hooks/use-tasks";
import {
  boardStatuses,
  columnAt,
  withMoves,
  type BoardMove,
  type BoardMoves,
} from "@/features/work/lib/task-board";
import type {
  WorkConfigItem,
  WorkTask,
  WorkTaskViewFilters,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

const ColumnSkeleton = () => (
  <div className="space-y-2" aria-busy="true">
    {[0, 1, 2].map((i) => (
      <Skeleton key={i} className="h-24 w-full rounded-lg" />
    ))}
  </div>
);

const COLUMN = "bg-muted/50 flex w-72 shrink-0 flex-col rounded-xl border";

function BoardColumn({
  project,
  status,
  statuses,
  filters,
  moves,
  canMove,
  onMove,
}: {
  project: string;
  status: WorkConfigItem;
  /** Every status of the project, for the menu of the cards. */
  statuses: WorkConfigItem[];
  filters: WorkTaskViewFilters;
  moves: BoardMoves;
  canMove: boolean;
  onMove: (task: WorkTask, to: WorkConfigItem) => void;
}) {
  const { t } = useLocale();
  const { query, ...loaded } = useBoardColumn(project, status.uuid, filters);
  const { items, total } = withMoves(loaded, status.uuid, moves);
  const { setNodeRef, isOver } = useDroppable({
    id: status.uuid,
    data: { status },
  });

  return (
    <section
      ref={setNodeRef}
      aria-label={status.name}
      className={cn(COLUMN, isOver && "border-ring bg-accent")}
    >
      <h3 className="flex items-center gap-2 px-3 pt-3 pb-2 font-medium">
        <ItemChip item={status} />
        {query.data ? (
          <span className="text-muted-foreground text-xs font-normal tabular-nums">
            <span aria-hidden>{total}</span>
            <span className="sr-only">
              {t("work.tasks.board.total", { count: total })}
            </span>
          </span>
        ) : null}
      </h3>
      <div className="max-h-[70dvh] min-h-40 flex-1 overflow-y-auto px-2 pb-2">
        {query.isLoading ? (
          <ColumnSkeleton />
        ) : (
          <PagedList
            query={query}
            empty={items.length ? null : t("work.tasks.board.empty")}
          >
            <ul className="space-y-2">
              {items.map((task) => (
                <TaskCard
                  key={task.uuid}
                  task={task}
                  statuses={statuses}
                  canMove={canMove}
                  isMoving={task.uuid in moves}
                  onMove={onMove}
                />
              ))}
            </ul>
          </PagedList>
        )}
      </div>
    </section>
  );
}

const without = (moves: BoardMoves, uuid: string) =>
  Object.fromEntries(Object.entries(moves).filter(([key]) => key !== uuid));

/**
 * The tasks of a project in a column for each status (TMS-27). Dropping a card
 * in another column gives it that status, with the rules of the API: waiting
 * for unfinished tasks is asked about, a refused card goes back.
 */
export function TaskBoard({
  project,
  filters,
  canMove,
}: {
  project: string;
  /** As in the list; the order is that of the cards in a column. */
  filters: WorkTaskViewFilters;
  canMove: boolean;
}) {
  const { t } = useLocale();
  const config = useWorkConfig({ type: "project", uuid: project });
  const [moves, setMoves] = useState<BoardMoves>({});
  const put = (move: BoardMove) =>
    setMoves((all) => ({ ...all, [move.task.uuid]: move }));
  const drop = (uuid: string) => setMoves((all) => without(all, uuid));
  const save = useMoveTask(project, ({ task, to }, error) => {
    if (isBlocked(error) && isApiError(error)) {
      // The card waits in the new column for the answer.
      put({
        task,
        to,
        blockers: error.details.flatMap((detail) => detail.message ?? []),
      });
    } else {
      drop(task.uuid);
    }
  });
  // Kept here: the card may leave its column while it is dragged.
  const [dragged, setDragged] = useState<WorkTask | null>(null);
  const [said, setSaid] = useState("");
  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 6 } }),
    // A short touch scrolls the column or opens the task.
    useSensor(TouchSensor, {
      activationConstraint: { delay: 250, tolerance: 8 },
    }),
  );

  const boardRef = useRef<HTMLDivElement>(null);
  const collisionDetection: CollisionDetection = ({
    pointerCoordinates,
    droppableRects,
  }) => {
    const board = boardRef.current?.getBoundingClientRect();
    if (!pointerCoordinates || !board) return [];
    const columns = [...droppableRects].map(([id, rect]) => ({ id, rect }));
    const column = columnAt(pointerCoordinates, board, columns);
    return column ? [{ id: column.id }] : [];
  };

  if (config.isError && !config.data) {
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t("work.tasks.board.load_failed")}
        onRetry={() => void config.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }

  const statuses = config.data?.statuses.items ?? [];
  const move = async (
    task: WorkTask,
    to: WorkConfigItem,
    ignoreBlockers = false,
  ) => {
    put({ task, to });
    try {
      await save({ task, to, ignoreBlockers });
    } catch {
      return; // handled as soon as it was refused
    }
    drop(task.uuid);
    setSaid(t("work.tasks.board.moved", { code: task.code, status: to.name }));
  };
  const start = (task: WorkTask, to: WorkConfigItem) => {
    if (task.status.uuid !== to.uuid && !(task.uuid in moves)) {
      void move(task, to);
    }
  };
  const onDragEnd = ({ over }: DragEndEvent) => {
    setDragged(null);
    const to = over?.data.current?.status as WorkConfigItem | undefined;
    if (dragged && to) start(dragged, to);
  };
  const asking = Object.values(moves).find((item) => item.blockers);

  return (
    <>
      <DndContext
        // The columns are named by the text below, in the language of the user.
        accessibility={{
          announcements: {
            onDragStart: () => undefined,
            onDragOver: () => undefined,
            onDragEnd: () => undefined,
            onDragCancel: () => undefined,
          },
          screenReaderInstructions: { draggable: "" },
        }}
        sensors={sensors}
        collisionDetection={collisionDetection}
        onDragStart={({ active }) =>
          setDragged((active.data.current?.task as WorkTask) ?? null)
        }
        onDragEnd={onDragEnd}
        onDragCancel={() => setDragged(null)}
      >
        {/* relative: keeps the hidden texts of far columns inside. */}
        <div
          ref={boardRef}
          className="relative flex gap-3 overflow-x-auto pb-2"
        >
          {config.data
            ? boardStatuses(statuses, filters.status).map((status) => (
                <BoardColumn
                  key={status.uuid}
                  project={project}
                  status={status}
                  statuses={statuses}
                  filters={filters}
                  moves={moves}
                  canMove={canMove}
                  onMove={start}
                />
              ))
            : [0, 1, 2, 3].map((i) => (
                <div key={i} className={cn(COLUMN, "p-2")}>
                  <ColumnSkeleton />
                </div>
              ))}
        </div>
        <DragOverlay dropAnimation={null}>
          {dragged ? (
            <div className="bg-card cursor-grabbing rounded-lg border p-3 pt-2 shadow-lg">
              <TaskCardBody task={dragged} title={dragged.title} />
            </div>
          ) : null}
        </DragOverlay>
      </DndContext>
      <p role="status" className="sr-only">
        {said}
      </p>
      {asking ? (
        <ConfirmDialog
          open
          title={t("work.tasks.blocked_title")}
          description={
            asking.blockers?.length
              ? t("work.tasks.blocked_description", {
                  tasks: asking.blockers.join(", "),
                })
              : t("work.tasks.blocked_hidden")
          }
          confirmLabel={t("work.tasks.actions.continue_anyway")}
          onCancel={() => drop(asking.task.uuid)}
          onConfirm={() => void move(asking.task, asking.to, true)}
        />
      ) : null}
    </>
  );
}
