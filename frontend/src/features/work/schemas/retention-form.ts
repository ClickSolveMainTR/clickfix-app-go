import { z } from "zod";

import type { WorkRetentionPeriods } from "@/features/work/types";

/** The types of data, with a draft suggestion in days. */
export const RETENTION_PERIODS = [
  { name: "deleted_task_days", suggested: 180 },
  { name: "departed_member_days", suggested: 180 },
  { name: "channel_message_days", suggested: 730 },
  { name: "access_record_days", suggested: 730 },
  { name: "time_entry_days", suggested: 1825 },
] as const;

export type RetentionPeriod = (typeof RETENTION_PERIODS)[number]["name"];

/** Client checks mirror `PUT /v1/work/retention` (TMS-83). Empty keeps the data. */
export function createRetentionSchema(t: (key: string) => string) {
  const days = z
    .string()
    .trim()
    .refine(
      (value) =>
        value === "" ||
        (/^\d+$/.test(value) && Number(value) >= 30 && Number(value) <= 36500),
      t("work.privacy.retention.invalid"),
    );
  return z.object({
    deleted_task_days: days,
    departed_member_days: days,
    channel_message_days: days,
    access_record_days: days,
    time_entry_days: days,
  });
}

export type RetentionFormValues = Record<RetentionPeriod, string>;

export function retentionFormValues(
  periods: WorkRetentionPeriods,
): RetentionFormValues {
  return Object.fromEntries(
    RETENTION_PERIODS.map(({ name }) => [name, String(periods[name] ?? "")]),
  ) as RetentionFormValues;
}

export function retentionPeriods(
  values: RetentionFormValues,
): WorkRetentionPeriods {
  return Object.fromEntries(
    RETENTION_PERIODS.map(({ name }) => [
      name,
      values[name].trim() === "" ? null : Number(values[name]),
    ]),
  );
}
