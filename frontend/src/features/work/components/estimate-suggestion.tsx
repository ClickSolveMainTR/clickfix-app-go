"use client";

import { Sparkles } from "lucide-react";
import { useFormContext, useWatch } from "react-hook-form";

import { Button } from "@/components/ui/button";
import {
  useProjectAI,
  useSuggestEstimate,
} from "@/features/work/hooks/use-estimate-suggestion";
import { durationInWords, roundEstimate } from "@/features/work/lib/duration";
import { pointSize, pointStep } from "@/features/work/lib/story-points";
import type { TaskFormValues } from "@/features/work/schemas/task-form";
import type { WorkEstimateSuggestion } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

function Suggestion({ data }: { data: WorkEstimateSuggestion }) {
  const { t, locale } = useLocale();
  const { setValue } = useFormContext<TaskFormValues>();
  const current = useWatch<TaskFormValues, "story_points">({
    name: "story_points",
  });
  const words = (seconds: number) => durationInWords(seconds, locale);
  const { story_points: points, seconds, similar } = data;
  if (points === null && seconds === null) {
    return (
      <p className="text-muted-foreground">
        {t(
          data.reason === "no_similar"
            ? "work.tasks.estimate.no_similar"
            : data.kind === "time"
              ? "work.tasks.estimate.no_history_time"
              : "work.tasks.estimate.no_history_points",
        )}
      </p>
    );
  }
  const times = similar.flatMap((task) => task.seconds ?? []);
  const applied = current === String(points);
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="font-medium">
          {points === null
            ? t("work.tasks.estimate.time", {
                time: words(roundEstimate(seconds ?? 0)),
              })
            : t(`work.tasks.points.work_${pointStep(points)}`, { points })}
        </p>
        {points === null ? null : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={applied}
            onClick={() =>
              setValue("story_points", String(points), { shouldDirty: true })
            }
          >
            {t(
              applied
                ? "work.tasks.estimate.applied"
                : "work.tasks.estimate.apply",
            )}
          </Button>
        )}
      </div>
      <p className="text-muted-foreground">
        {t(
          points === null
            ? "work.tasks.estimate.time_hint"
            : "work.tasks.estimate.points_hint",
        )}
      </p>
      <p>
        {points === null && times.length > 1
          ? t("work.tasks.estimate.range", {
              count: times.length,
              min: words(Math.min(...times)),
              max: words(Math.max(...times)),
            })
          : t("work.tasks.estimate.similar")}
      </p>
      <ul className="space-y-1">
        {similar.map((task) => (
          <li key={task.uuid} className="break-words">
            <span className="text-muted-foreground">{task.code}</span>{" "}
            {task.title}:{" "}
            {[
              points !== null && task.story_points !== null
                ? t("work.tasks.estimate.task_points", {
                    size: pointSize(task.story_points, t),
                    points: task.story_points,
                  })
                : "",
              task.seconds === null
                ? ""
                : points === null
                  ? words(task.seconds)
                  : t("work.tasks.estimate.task_time", {
                      time: words(task.seconds),
                    }),
            ]
              .filter(Boolean)
              .join(", ")}
          </li>
        ))}
      </ul>
    </>
  );
}

/** "Tahmin öner" of the new task form (TMS-75). Hidden where AI is off. */
export function EstimateSuggestion({ project }: { project: string }) {
  const { t } = useLocale();
  const ai = useProjectAI(project);
  const suggest = useSuggestEstimate(project);
  const [title, description] = useWatch<
    TaskFormValues,
    ["title", "description"]
  >({ name: ["title", "description"] });

  if (!ai.data?.available) return null;
  // An answer is about the text it was asked for, not about a later one.
  const asked = suggest.variables;
  const fresh = asked?.title === title && asked?.description === description;
  return (
    <div className="space-y-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={!title.trim() || suggest.isPending}
        onClick={() => suggest.mutate({ title, description })}
      >
        <Sparkles className="size-4" />
        {t(
          suggest.isPending
            ? "work.tasks.estimate.loading"
            : "work.tasks.estimate.action",
        )}
      </Button>
      <div aria-live="polite">
        {fresh && suggest.data ? (
          <div className="space-y-2 rounded-md border p-3 text-sm">
            <Suggestion data={suggest.data} />
          </div>
        ) : fresh && suggest.isError ? (
          <p className="text-destructive text-sm">{suggest.error.message}</p>
        ) : null}
      </div>
    </div>
  );
}
