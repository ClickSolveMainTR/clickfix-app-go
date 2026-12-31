"use client";

import { useState } from "react";

import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import {
  useMorningSummarySettings,
  useSaveMorningSummarySettings,
} from "@/features/work/hooks/use-morning-summary";
import { hourLabel, validHours } from "@/features/work/lib/morning-summary";
import type { WorkMorningSummarySettings } from "@/features/work/types";
import { SettingsCardState } from "@/features/work/components/settings-card-state";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";

const START_HOURS = Array.from({ length: 24 }, (_, hour) => hour);
const END_HOURS = Array.from({ length: 24 }, (_, hour) => hour + 1);

/** Turns the morning summary on for the organization and sets its hours (CF-296). */
export function MorningSummarySettingsCard() {
  const query = useMorningSummarySettings();
  if (!query.data) return <SettingsCardState query={query} />;
  // A new draft whenever the saved hours change.
  return (
    <SettingsForm
      key={`${query.data.start_hour}-${query.data.end_hour}`}
      settings={query.data}
    />
  );
}

function SettingsForm({ settings }: { settings: WorkMorningSummarySettings }) {
  const { t } = useLocale();
  const save = useSaveMorningSummarySettings();
  const [start, setStart] = useState(settings.start_hour);
  const [end, setEnd] = useState(settings.end_hour);
  const locked = !settings.can_manage || save.isPending;
  const dirty = start !== settings.start_hour || end !== settings.end_hour;
  const valid = validHours(start, end);
  const refused =
    isApiError(save.error) && save.error.isValidation && dirty
      ? "work.morning_summary.errors.invalid_hours"
      : null;
  const problem = valid ? refused : "work.morning_summary.errors.invalid_hours";

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("work.morning_summary.settings.title")}</CardTitle>
        <CardDescription>
          {t("work.morning_summary.settings.description")}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex items-center gap-3">
          <Switch
            id="work-morning-summary"
            checked={settings.enabled}
            disabled={locked}
            onCheckedChange={(enabled) => save.mutate({ enabled })}
          />
          <Label htmlFor="work-morning-summary">
            {t("work.morning_summary.settings.enabled")}
          </Label>
        </div>
        <div className="flex flex-wrap items-end gap-3">
          <HourSelect
            id="work-morning-summary-start"
            label={t("work.morning_summary.settings.start_hour")}
            hours={START_HOURS}
            value={start}
            disabled={locked}
            onChange={(hour) => {
              save.reset();
              setStart(hour);
            }}
          />
          <HourSelect
            id="work-morning-summary-end"
            label={t("work.morning_summary.settings.end_hour")}
            hours={END_HOURS}
            value={end}
            disabled={locked}
            onChange={(hour) => {
              save.reset();
              setEnd(hour);
            }}
          />
          {settings.can_manage ? (
            <Button
              size="sm"
              disabled={!dirty || !valid || save.isPending}
              onClick={() => save.mutate({ start_hour: start, end_hour: end })}
            >
              {t("work.morning_summary.settings.save_hours")}
            </Button>
          ) : null}
        </div>
        {problem ? (
          <p role="alert" className="text-destructive text-sm">
            {t(problem)}
          </p>
        ) : null}
        <p className="text-muted-foreground text-sm">
          {t("work.morning_summary.settings.timezone", {
            timezone: settings.timezone,
          })}
        </p>
        {settings.can_manage ? null : (
          <p className="text-muted-foreground text-sm">
            {t("work.morning_summary.settings.admin_only")}
          </p>
        )}
      </CardContent>
    </Card>
  );
}

function HourSelect({
  id,
  label,
  hours,
  value,
  disabled,
  onChange,
}: {
  id: string;
  label: string;
  hours: number[];
  value: number;
  disabled: boolean;
  onChange: (hour: number) => void;
}) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Select
        value={String(value)}
        onValueChange={(next) => onChange(Number(next))}
        disabled={disabled}
      >
        <SelectTrigger id={id} className="w-32">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {hours.map((hour) => (
            <SelectItem key={hour} value={String(hour)}>
              {hourLabel(hour)}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  );
}
