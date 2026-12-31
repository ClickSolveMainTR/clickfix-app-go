"use client";

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import {
  useOverdueSettings,
  useSaveOverdueSettings,
} from "@/features/work/hooks/use-overdue";
import { SettingsCardState } from "@/features/work/components/settings-card-state";
import { useLocale } from "@/providers/locale-provider";

/** Turns the overdue task notices to managers on for the organization (CF-297). */
export function OverdueSettingsCard() {
  const { t } = useLocale();
  const query = useOverdueSettings();
  const save = useSaveOverdueSettings();
  const settings = query.data;
  if (!settings) return <SettingsCardState query={query} />;

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("work.overdue.settings.title")}</CardTitle>
        <CardDescription>
          {t("work.overdue.settings.description")}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex items-center gap-3">
          <Switch
            id="work-overdue-notices"
            checked={settings.enabled}
            disabled={!settings.can_manage || save.isPending}
            onCheckedChange={(enabled) => save.mutate({ enabled })}
          />
          <Label htmlFor="work-overdue-notices">
            {t("work.overdue.settings.enabled")}
          </Label>
        </div>
        {settings.can_manage ? null : (
          <p className="text-muted-foreground text-sm">
            {t("work.overdue.settings.admin_only")}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
