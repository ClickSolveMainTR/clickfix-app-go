"use client";

import { Columns3, List } from "lucide-react";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import type { RowSelectionState } from "@tanstack/react-table";

import {
  EntityTable,
  EntityToolbar,
  useServerListState,
} from "@/components/entity";
import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { routes } from "@/config/routes";
import { personName } from "@/features/teams/types";
import { TaskBoard } from "@/features/work/components/task-board";
import { TaskBoardSort } from "@/features/work/components/task-board-sort";
import { TaskBulkBar } from "@/features/work/components/task-bulk-bar";
import { TaskViewsMenu } from "@/features/work/components/task-views-menu";
import {
  useTasksColumns,
  type TaskFilterOptions,
} from "@/features/work/components/tasks-columns";
import { WorkExportMenu } from "@/features/work/components/work-export-menu";
import { useWorkConfig } from "@/features/work/hooks/use-config";
import { useProjectMembers } from "@/features/work/hooks/use-projects";
import { useProjectTasksLive } from "@/features/work/hooks/use-task-live";
import {
  useRefreshTasks,
  useTasksList,
} from "@/features/work/hooks/use-task-list";
import { boardSort } from "@/features/work/lib/task-board";
import {
  fromViewFilters,
  sameFilters,
  toViewFilters,
  type TaskListState,
  toListQuery,
} from "@/features/work/lib/task-view";
import type {
  WorkConfigItem,
  WorkProjectDetail,
  WorkTaskView,
} from "@/features/work/types";
import { useLocalStorage } from "@/hooks/use-local-storage";
import { useLocale } from "@/providers/locale-provider";

const toOptions = (items: WorkConfigItem[] | undefined) =>
  (items ?? []).map(({ uuid, name }) => ({ value: uuid, label: name }));

const NOTHING_SELECTED: RowSelectionState = {};

/**
 * The tasks of a project as a list with bulk changes (TMS-26) or as a board
 * (TMS-27). Both have the same filters, order and saved views.
 */
export function ProjectTasksTab({
  project,
  canEdit,
  canShare,
}: {
  project: WorkProjectDetail;
  canEdit: boolean;
  /** May change the views everybody sees. */
  canShare: boolean;
}) {
  const { t } = useLocale();
  const router = useRouter();
  const list = useServerListState({ initialSort: "", initialPageSize: 20 });
  const [mode, setMode] = useLocalStorage<"list" | "board">(
    "tenant-work-tasks-mode",
    "list",
  );
  const board = mode === "board";
  const [root, setRoot] = useState(false);
  const [viewUuid, setViewUuid] = useState<string | null>(null);
  const config = useWorkConfig({ type: "project", uuid: project.uuid }).data;
  const members = useProjectMembers(project.uuid).data;

  const people = useMemo(
    () =>
      (members ?? []).map((member) => ({
        value: member.uuid,
        label: personName(member),
      })),
    [members],
  );
  const options = useMemo<TaskFilterOptions>(
    () => ({
      status: toOptions(config?.statuses.items),
      priority: toOptions(config?.priorities.items),
      label: toOptions(config?.labels.items),
      assignee: [
        { value: "me", label: t("work.tasks.list.me") },
        { value: "none", label: t("work.tasks.unassigned") },
        ...people,
      ],
    }),
    [config, people, t],
  );

  const { params, columnFilters, sorting, globalFilter } = list;
  const { limit, offset, q = "" } = params;
  const filters = useMemo(
    () => toViewFilters({ q, columnFilters, sorting, root }),
    [columnFilters, q, root, sorting],
  );
  const query = useTasksList(
    project.uuid,
    filters,
    { limit, offset },
    { enabled: !board },
  );
  useProjectTasksLive(project.uuid);
  const { refresh, isFetching } = useRefreshTasks(project.uuid);
  const cards = boardSort(sorting);
  const items = query.data?.items ?? [];

  // Selected are rows on screen: another page or filter starts from nothing.
  const listKey = JSON.stringify([filters, limit, offset]);
  const [selection, setSelection] = useState({
    key: "",
    rows: NOTHING_SELECTED,
  });
  const rowSelection =
    selection.key === listKey ? selection.rows : NOTHING_SELECTED;
  const selected = items.filter((task) => rowSelection[task.uuid]);

  const columns = useTasksColumns({
    options,
    selectable: canEdit,
    storyPoints: project.effective_estimation_measure === "story_points",
  });

  // What is typed counts at once, also before the list has searched for it.
  const state: TaskListState = {
    q: globalFilter,
    columnFilters,
    sorting,
    root,
  };
  const stateOf = (view: WorkTaskView) =>
    fromViewFilters(
      view.filters,
      config && {
        status: options.status.map((option) => option.value),
        priority: options.priority.map((option) => option.value),
        label: options.label.map((option) => option.value),
      },
    );
  const show = (next: TaskListState) => {
    list.onGlobalFilterChange(next.q);
    list.onColumnFiltersChange(next.columnFilters);
    list.onSortingChange(next.sorting);
    setRoot(next.root);
  };
  const filtered = Object.keys(filters).some((key) => key !== "sort");

  return (
    <EntityTable
      columns={columns}
      data={items}
      getRowId={(task) => task.uuid}
      onRowClick={(task) => router.push(routes.cms.workTask(task.uuid))}
      isLoading={query.isLoading}
      isError={query.isError}
      errorDescription={t("work.tasks.list.load_failed")}
      onRetry={() => void query.refetch()}
      emptyTitle={t(
        filtered
          ? "work.tasks.list.empty_filtered_title"
          : "work.tasks.list.empty_title",
      )}
      emptyDescription={t(
        filtered
          ? "work.tasks.list.empty_filtered_description"
          : "work.tasks.list.empty_description",
      )}
      searchPlaceholder={t("work.tasks.list.search")}
      total={query.data?.total ?? 0}
      state={{
        ...list.tableState,
        rowSelection,
        onRowSelectionChange: (updater) =>
          setSelection({
            key: listKey,
            rows:
              typeof updater === "function" ? updater(rowSelection) : updater,
          }),
      }}
      features={{
        persistKey: "tenant-work-tasks-v1",
        multiSort: false,
        rowSelection: canEdit,
      }}
      body={
        board ? (
          <TaskBoard
            project={project.uuid}
            filters={{
              ...filters,
              sort: `${cards.desc ? "-" : ""}${cards.id}`,
            }}
            canMove={canEdit}
          />
        ) : undefined
      }
      toolbarExtra={
        <>
          <ToggleGroup
            type="single"
            variant="outline"
            value={mode}
            onValueChange={(next) => {
              if (next) setMode(next as typeof mode);
            }}
            aria-label={t("work.tasks.board.mode")}
          >
            <ToggleGroupItem value="list">
              <List className="size-4" />
              {t("work.tasks.board.mode_list")}
            </ToggleGroupItem>
            <ToggleGroupItem value="board">
              <Columns3 className="size-4" />
              {t("work.tasks.board.mode_board")}
            </ToggleGroupItem>
          </ToggleGroup>
          {board ? (
            <TaskBoardSort sorting={sorting} onChange={list.onSortingChange} />
          ) : null}
          <TaskViewsMenu
            project={project.uuid}
            canShare={canShare}
            activeUuid={viewUuid}
            isChanged={(view) => !sameFilters(stateOf(view), state)}
            current={() => toViewFilters(state)}
            onOpen={(view) => {
              setViewUuid(view?.uuid ?? null);
              show(view ? stateOf(view) : fromViewFilters({}));
            }}
          />
          <Button
            type="button"
            size="sm"
            variant={root ? "secondary" : "outline"}
            className="h-9"
            aria-pressed={root}
            onClick={() => {
              setRoot(!root);
              list.setPagination((prev) => ({ ...prev, pageIndex: 0 }));
            }}
          >
            {t("work.tasks.list.hide_subtasks")}
          </Button>
          <WorkExportMenu
            path="/v1/work/projects/{uuid}/tasks/export"
            uuid={project.uuid}
            query={toListQuery(filters)}
            total={query.data?.total}
          />
          <EntityToolbar onRefresh={refresh} refreshDisabled={isFetching} />
          {!board && selected.length && config ? (
            <TaskBulkBar
              project={project.uuid}
              tasks={selected}
              statuses={config.statuses.items}
              priorities={config.priorities.items}
              people={people}
              onDone={() => setSelection({ key: "", rows: NOTHING_SELECTED })}
            />
          ) : null}
        </>
      }
    />
  );
}
