"use client";

import { DatePicker } from "@/components/ui/date-picker";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { type Period, periodProblem } from "@/features/work/lib/temporary";
import { useLocale } from "@/providers/locale-provider";

/** Permanent or temporary access, with its first and last day (TMS-12). */
export function PeriodField({
  value,
  onChange,
}: {
  value: Period;
  onChange: (value: Period) => void;
}) {
  const { t } = useLocale();
  const problem = periodProblem(value);
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-col gap-2 sm:flex-row sm:flex-wrap sm:items-center">
        <Select
          value={value.temporary ? "temporary" : "permanent"}
          onValueChange={(next) =>
            onChange({ ...value, temporary: next === "temporary" })
          }
        >
          <SelectTrigger
            className="h-9 sm:w-36"
            aria-label={t("work.access.period.label")}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="permanent">
              {t("work.access.period.permanent")}
            </SelectItem>
            <SelectItem value="temporary">
              {t("work.access.period.temporary")}
            </SelectItem>
          </SelectContent>
        </Select>
        {value.temporary ? (
          <>
            <DatePicker
              value={value.starts}
              onChange={(starts) => onChange({ ...value, starts })}
              placeholder={t("work.access.period.starts_now")}
              aria-label={t("work.access.period.starts")}
              displayFormat="PP"
              className="sm:w-44"
            />
            <DatePicker
              value={value.ends}
              onChange={(ends) => onChange({ ...value, ends })}
              placeholder={t("work.access.period.ends")}
              aria-label={t("work.access.period.ends")}
              aria-invalid={Boolean(problem)}
              displayFormat="PP"
              className="sm:w-44"
            />
          </>
        ) : null}
      </div>
      {problem ? (
        <p className="text-destructive text-xs" role="alert">
          {t(`work.access.period.problems.${problem}`)}
        </p>
      ) : null}
    </div>
  );
}
