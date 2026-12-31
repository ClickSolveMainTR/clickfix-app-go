"use client";

import { addDays, addMonths, format, subDays } from "date-fns";
import {
  CalendarRange,
  CheckSquare,
  ChevronLeft,
  ChevronRight,
  Flag,
} from "lucide-react";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { routes } from "@/config/routes";
import { CalendarViews } from "@/features/calendar/components/views/calendar-views";
import {
  AGENDA_DAYS,
  visibleRange,
  type CalendarView,
  type CalendarViewItem,
} from "@/features/calendar/components/views/types";
import { useWorkCalendar } from "@/features/work/hooks/use-work-calendar";
import { calendarDay, calendarEnd } from "@/features/work/lib/calendar-items";
import type { WorkCalendarItem } from "@/features/work/types";
import { dateFnsLocale } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

const KINDS = {
  task: { color: "blue", icon: CheckSquare },
  sprint: { color: "violet", icon: CalendarRange },
  milestone: { color: "amber", icon: Flag },
} as const;

type Kind = keyof typeof KINDS;

/**
 * Due tasks, sprints and milestones of one project, or of every visible one
 * (TMS-35). It only shows: dates are changed where the thing is edited.
 */
export function WorkCalendarView({ project }: { project?: string }) {
  const { t, locale } = useLocale();
  const router = useRouter();
  const [view, setView] = useState<CalendarView>("month");
  const [date, setDate] = useState(() => new Date());
  const [shown, setShown] = useState<string[]>(Object.keys(KINDS));
  const range = visibleRange(view, date);
  const query = useWorkCalendar(
    format(range.from, "yyyy-MM-dd"),
    format(range.to, "yyyy-MM-dd"),
    project,
  );

  const { items, byId } = useMemo(() => {
    const map = new Map<string, WorkCalendarItem>();
    const out: CalendarViewItem[] = [];
    for (const item of query.data?.items ?? []) {
      if (!shown.includes(item.kind)) continue;
      const id = `${item.kind}:${item.uuid}`;
      map.set(id, item);
      out.push({
        id,
        title: item.code ? `${item.code} ${item.title}` : item.title,
        subtitle: project ? null : item.project_name,
        start: calendarDay(item.start_date),
        end: calendarEnd(item.end_date),
        allDay: true,
        color: KINDS[item.kind].color,
        icon: KINDS[item.kind].icon,
        muted: item.done,
        editable: false,
      });
    }
    return { items: out, byId: map };
  }, [project, query.data, shown]);

  const open = (viewItem: CalendarViewItem) => {
    const item = byId.get(viewItem.id);
    if (!item) return;
    router.push(
      item.kind === "task"
        ? routes.cms.workTask(item.uuid)
        : `${routes.cms.workProject(item.project_uuid)}?tab=${item.kind}s`,
    );
  };
  const step = (dir: 1 | -1) =>
    setDate((d) =>
      view === "month"
        ? addMonths(d, dir)
        : dir > 0
          ? addDays(d, AGENDA_DAYS)
          : subDays(d, AGENDA_DAYS),
    );
  const dfLocale = dateFnsLocale(locale);
  const title =
    view === "month"
      ? format(date, "LLLL yyyy", { locale: dfLocale })
      : `${format(range.from, "d MMM", { locale: dfLocale })} – ${format(subDays(range.to, 1), "d MMM yyyy", { locale: dfLocale })}`;

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => setDate(new Date())}
        >
          {t("work.calendar.today")}
        </Button>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          aria-label={t("work.calendar.previous")}
          onClick={() => step(-1)}
        >
          <ChevronLeft className="size-4" />
        </Button>
        <Button
          type="button"
          size="icon"
          variant="ghost"
          aria-label={t("work.calendar.next")}
          onClick={() => step(1)}
        >
          <ChevronRight className="size-4" />
        </Button>
        <h2 className="mr-auto font-medium capitalize">{title}</h2>
        <ToggleGroup
          type="multiple"
          className="max-w-full overflow-x-auto"
          variant="outline"
          size="sm"
          value={shown}
          onValueChange={setShown}
        >
          {(Object.keys(KINDS) as Kind[]).map((kind) => {
            const Icon = KINDS[kind].icon;
            return (
              <ToggleGroupItem key={kind} value={kind}>
                <Icon className="hidden size-4 sm:block" />
                {t(`work.calendar.layers.${kind}`)}
              </ToggleGroupItem>
            );
          })}
        </ToggleGroup>
        <ToggleGroup
          type="single"
          variant="outline"
          size="sm"
          aria-label={t("work.calendar.view")}
          value={view}
          onValueChange={(next) => next && setView(next as CalendarView)}
        >
          <ToggleGroupItem value="month">
            {t("work.calendar.views.month")}
          </ToggleGroupItem>
          <ToggleGroupItem value="agenda">
            {t("work.calendar.views.agenda")}
          </ToggleGroupItem>
        </ToggleGroup>
      </div>
      {query.data?.truncated ? (
        <p className="text-muted-foreground text-sm">
          {t("work.calendar.truncated")}
        </p>
      ) : null}
      {query.isError ? (
        <ErrorState
          title={t("work.calendar.load_failed")}
          onRetry={() => void query.refetch()}
        />
      ) : (
        <div className="h-[70vh] min-h-[28rem] rounded-lg border">
          <CalendarViews
            items={items}
            view={view}
            date={date}
            loading={query.isFetching}
            onDateChange={setDate}
            onViewChange={(next) =>
              setView(next === "month" ? "month" : "agenda")
            }
            onItemClick={open}
            onSlotClick={() => {}}
          />
        </div>
      )}
    </div>
  );
}
