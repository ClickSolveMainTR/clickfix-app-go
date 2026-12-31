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
  useCodeMapSettings,
  useSaveCodeMapSettings,
} from "@/features/work/hooks/use-code-map";
import { SettingsCardState } from "@/features/work/components/settings-card-state";
import { useLocale } from "@/providers/locale-provider";

/** Turns the code map of projects on for the organization (CF-292). */
export function CodeMapSettingsCard() {
  const { t } = useLocale();
  const query = useCodeMapSettings();
  const save = useSaveCodeMapSettings();
  if (!query.data) return <SettingsCardState query={query} />;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("work.code_map.settings.title")}</CardTitle>
        <CardDescription>
          {t("work.code_map.settings.description")}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-2">
        <div className="flex items-center gap-3">
          <Switch
            id="work-code-map"
            checked={query.data.enabled}
            disabled={!query.data.can_manage || save.isPending}
            onCheckedChange={(enabled) => save.mutate(enabled)}
          />
          <Label htmlFor="work-code-map">
            {t("work.code_map.settings.enabled")}
          </Label>
        </div>
        {query.data.can_manage ? null : (
          <p className="text-muted-foreground text-sm">
            {t("work.code_map.settings.admin_only")}
          </p>
        )}
      </CardContent>
    </Card>
  );
}
