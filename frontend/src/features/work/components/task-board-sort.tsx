"use client";

import type { SortingState } from "@tanstack/react-table";
import { ArrowDown, ArrowUp } from "lucide-react";

import { ToolbarIconButton } from "@/components/tables/toolbar-icon-button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  BOARD_SORTS,
  boardSort,
  defaultDesc,
  type BoardSort,
} from "@/features/work/lib/task-board";
import { useLocale } from "@/providers/locale-provider";

/** The order of the cards; the list has its column headers for that. */
export function TaskBoardSort({
  sorting,
  onChange,
}: {
  sorting: SortingState;
  onChange: (sorting: SortingState) => void;
}) {
  const { t } = useLocale();
  const { id, desc } = boardSort(sorting);
  const Arrow = desc ? ArrowDown : ArrowUp;
  return (
    <div className="flex items-center gap-1">
      <Select
        value={id}
        onValueChange={(next) =>
          onChange([{ id: next, desc: defaultDesc(next as BoardSort) }])
        }
      >
        <SelectTrigger
          className="h-9 w-44"
          aria-label={t("work.tasks.board.sort")}
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {BOARD_SORTS.map((sort) => (
            <SelectItem key={sort} value={sort}>
              {t(`work.tasks.fields.${sort}`)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <ToolbarIconButton
        label={t(desc ? "table.sort_asc" : "table.sort_desc")}
        onClick={() => onChange([{ id, desc: !desc }])}
      >
        <Arrow className="size-4" />
      </ToolbarIconButton>
    </div>
  );
}
