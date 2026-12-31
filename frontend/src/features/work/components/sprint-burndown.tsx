"use client";

import { CartesianGrid, Line, LineChart, XAxis, YAxis } from "recharts";

import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
} from "@/components/ui/chart";
import { burndownSeries } from "@/features/work/lib/burndown";
import type { WorkSprintDetail } from "@/features/work/types";
import { date } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** Remaining work of a sprint by day, next to the ideal line (TMS-32). */
export function SprintBurndown({
  detail,
  unit,
}: {
  detail: WorkSprintDetail;
  unit: "tasks" | "points";
}) {
  const { t, locale } = useLocale();
  const data = burndownSeries(detail, unit);
  if (data.length === 0)
    return (
      <p className="text-muted-foreground text-sm">
        {t("work.sprints.no_burndown")}
      </p>
    );
  return (
    <ChartContainer
      className="h-64 w-full"
      config={{
        remaining: {
          label: t(`work.sprints.remaining_${unit}`),
          color: "var(--chart-1)",
        },
        ideal: {
          label: t("work.sprints.ideal"),
          color: "var(--muted-foreground)",
        },
      }}
    >
      <LineChart data={data} margin={{ left: 0, right: 12, top: 8 }}>
        <CartesianGrid vertical={false} />
        <XAxis
          dataKey="date"
          tickLine={false}
          axisLine={false}
          tickFormatter={(value: string) => date(value, "d MMM", locale)}
        />
        <YAxis allowDecimals={false} width={32} />
        <ChartTooltip content={<ChartTooltipContent />} />
        <ChartLegend content={<ChartLegendContent />} />
        <Line
          dataKey="ideal"
          stroke="var(--color-ideal)"
          strokeDasharray="4 4"
          dot={false}
          isAnimationActive={false}
        />
        <Line
          dataKey="remaining"
          stroke="var(--color-remaining)"
          strokeWidth={2}
          dot
          isAnimationActive={false}
        />
      </LineChart>
    </ChartContainer>
  );
}
