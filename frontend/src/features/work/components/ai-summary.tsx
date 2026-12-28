"use client";

import { Sparkles } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
  useAISummary,
  useWorkAISettings,
} from "@/features/work/hooks/use-ai-summary";
import { useProjectAI } from "@/features/work/hooks/use-estimate-suggestion";
import { summaryService } from "@/features/work/services/summary.service";
import type {
  WorkChannel,
  WorkSummary,
  WorkSummaryInput,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

/** The "Özetle" button and what came back (TMS-73). Nothing is saved. */
function Summary({
  run,
}: {
  run: (slug: string, body: WorkSummaryInput) => Promise<WorkSummary>;
}) {
  const { t } = useLocale();
  const { mutate, data, error, isPending } = useAISummary(run);
  return (
    <div className="min-w-0 space-y-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={isPending}
        onClick={() => mutate()}
      >
        <Sparkles className="size-4" />
        {t(
          isPending
            ? "work.summary.loading"
            : data?.summary
              ? "work.summary.again"
              : "work.summary.action",
        )}
      </Button>
      <div aria-live="polite">
        {data?.reason ? (
          <p className="text-muted-foreground text-sm">
            {t("work.summary.no_text")}
          </p>
        ) : data ? (
          <div className="space-y-2 rounded-md border p-3 text-sm [overflow-wrap:anywhere]">
            <p className="whitespace-pre-wrap">{data.summary}</p>
            {data.open_items.length > 0 ? (
              <div className="space-y-1">
                <p className="font-medium">{t("work.summary.open_items")}</p>
                <ul className="list-disc space-y-1 ps-5">
                  {data.open_items.map((item, index) => (
                    <li key={index}>{item}</li>
                  ))}
                </ul>
              </div>
            ) : null}
            <p className="text-muted-foreground text-xs">
              {data.partial ? `${t("work.summary.partial")} ` : null}
              {t("work.summary.hint")}
            </p>
          </div>
        ) : error ? (
          <p className="text-destructive text-sm">{error.message}</p>
        ) : null}
      </div>
    </div>
  );
}

/** Of a task and its comments. Hidden where AI is off. */
export function TaskSummary({
  task,
  project,
}: {
  task: string;
  project: string;
}) {
  const ai = useProjectAI(project);
  if (!ai.data?.available) return null;
  return (
    <Summary
      key={task}
      run={(slug, body) => summaryService.task(slug, task, body)}
    />
  );
}

/** Of a request. Hidden where AI may not read what customers wrote. */
export function RequestSummary({
  conversation,
  project,
}: {
  conversation: string;
  project: string;
}) {
  const ai = useProjectAI(project);
  if (!ai.data?.available || !ai.data.customer_data) return null;
  return (
    <Summary
      key={conversation}
      run={(slug, body) => summaryService.request(slug, conversation, body)}
    />
  );
}

/**
 * Of a message in a channel and its replies. The setting of the project counts
 * in its channel, that of the organization elsewhere.
 */
export function ThreadSummary({
  channel,
  message,
}: {
  channel: Pick<WorkChannel, "uuid" | "scope" | "scope_uuid">;
  message: string;
}) {
  const ofProject = channel.scope === "project";
  const project = useProjectAI(ofProject ? channel.scope_uuid : "");
  const settings = useWorkAISettings(!ofProject);
  const available = ofProject
    ? project.data?.available
    : settings.data?.enabled && settings.data.providers.length > 0;
  if (!available) return null;
  return (
    <Summary
      key={message}
      run={(slug, body) =>
        summaryService.thread(slug, channel.uuid, message, body)
      }
    />
  );
}
