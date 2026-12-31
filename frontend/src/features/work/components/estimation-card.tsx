"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { estimationService } from "@/features/work/services/estimation.service";
import { SettingsCardState } from "@/features/work/components/settings-card-state";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const UNSET = "unset";

/** The default estimation measure of a department (TMS-30). */
export function EstimationCard({ department }: { department: string }) {
  const { t } = useLocale();
  const { active } = useActiveOrganization();
  const slug = active?.slug ?? "";
  const queryClient = useQueryClient();
  const queryKey = ["tenant", slug, "work", "estimation", department];
  const query = useQuery({
    queryKey,
    queryFn: () => estimationService.get(slug, department),
    enabled: Boolean(slug && department),
  });
  const save = useMutation({
    mutationFn: (value: string) =>
      estimationService.save(
        slug,
        department,
        value === UNSET
          ? null
          : (value as "none" | "story_points" | "time_tracking"),
      ),
    onSuccess: (data) => {
      queryClient.setQueryData(queryKey, data);
      // Projects that follow the department show the new measure.
      void queryClient.invalidateQueries({
        queryKey: ["tenant", slug, "work"],
      });
      appToast.success(t("work.estimation.saved"));
    },
    onError: () => appToast.error(t("common.error_generic")),
  });

  if (!query.data) return <SettingsCardState query={query} />;
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("work.estimation.title")}</CardTitle>
        <CardDescription>{t("work.estimation.description")}</CardDescription>
      </CardHeader>
      <CardContent>
        <Select
          value={query.data.measure ?? UNSET}
          onValueChange={(value) => save.mutate(value)}
          disabled={!query.data.can_manage || save.isPending}
        >
          <SelectTrigger
            className="w-64"
            aria-label={t("work.estimation.title")}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={UNSET}>{t("work.estimation.unset")}</SelectItem>
            <SelectItem value="none">{t("work.estimation.none")}</SelectItem>
            <SelectItem value="story_points">
              {t("work.estimation.story_points")}
            </SelectItem>
            <SelectItem value="time_tracking">
              {t("work.estimation.time_tracking")}
            </SelectItem>
          </SelectContent>
        </Select>
        <p className="text-muted-foreground mt-2 text-sm">
          {t("work.estimation.options_hint")}
        </p>
      </CardContent>
    </Card>
  );
}
