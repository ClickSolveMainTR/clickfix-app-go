"use client";

import { Loader2, Pencil, RefreshCw, Sparkles, Square, X } from "lucide-react";
import Link from "next/link";
import { useState } from "react";

import { AppDialog } from "@/components/dialogs/app-dialog";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { routes } from "@/config/routes";
import { useCodeMap } from "@/features/work/hooks/use-code-map";
import {
  preAnalysisErrorKey,
  preAnalysisReasonKey,
  useEditPreAnalysis,
  useGeneratePreAnalysis,
  usePreAnalysisSettings,
  useRejectPreAnalysis,
  useRequestPreAnalysis,
  useSavePreAnalysisSettings,
  useTaskPreAnalyses,
} from "@/features/work/hooks/use-pre-analysis";
import { durationInWords } from "@/features/work/lib/duration";
import type { WorkPreAnalysis } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const SUMMARY_MAX = 4000;
const ITEMS_MAX = 20;
const ITEM_MAX = 300;
const NONE = "none";

/** One entry per line, trimmed, without blanks or repeats. */
function lines(value: string) {
  return [
    ...new Set(
      value
        .split("\n")
        .map((line) => line.trim())
        .filter(Boolean),
    ),
  ];
}

function tooLong(items: string[]) {
  return (
    items.length > ITEMS_MAX || items.some((item) => item.length > ITEM_MAX)
  );
}

/**
 * Turns the AI pre-analysis of new requests on for a project (CF-293). Off by
 * default; only those who manage the project change it.
 */
export function ProjectPreAnalysisCard({
  project,
  archived,
}: {
  project: string;
  archived: boolean;
}) {
  const { t } = useLocale();
  const query = usePreAnalysisSettings(project);
  const save = useSavePreAnalysisSettings(project);
  if (!query.data) return null;
  const id = `work-pre-analysis-${project}`;
  return (
    <EntitySectionCard
      title={t("work.pre_analysis.settings.title")}
      description={t("work.pre_analysis.settings.description")}
    >
      <div className="space-y-2">
        <div className="flex items-center gap-3">
          <Switch
            id={id}
            checked={query.data.enabled}
            disabled={!query.data.can_manage || archived || save.isPending}
            onCheckedChange={(enabled) => save.mutate(enabled)}
          />
          <Label htmlFor={id}>{t("work.pre_analysis.settings.enabled")}</Label>
        </div>
        {query.data.can_manage ? null : (
          <p className="text-muted-foreground text-sm">
            {t("work.pre_analysis.settings.managers_only")}
          </p>
        )}
      </div>
    </EntitySectionCard>
  );
}

function Estimate({ analysis }: { analysis: WorkPreAnalysis }) {
  const { t, locale } = useLocale();
  const estimate = analysis.estimate;
  if (!estimate) return null;
  const value =
    estimate.kind === "story_points"
      ? estimate.story_points !== null
        ? t("work.pre_analysis.estimate_points", {
            count: estimate.story_points,
          })
        : null
      : estimate.seconds !== null
        ? durationInWords(estimate.seconds, locale)
        : null;
  if (!value) return null;
  return (
    <p className="text-xs">
      <span className="text-muted-foreground">
        {t("work.pre_analysis.estimate")}:
      </span>{" "}
      {value}
    </p>
  );
}

function List({ title, items }: { title: string; items: string[] }) {
  if (!items.length) return null;
  return (
    <div className="space-y-1">
      <p className="text-muted-foreground text-xs font-medium">{title}</p>
      <ul className="list-disc space-y-0.5 ps-4 text-sm">
        {items.map((item, index) => (
          <li key={index}>{item}</li>
        ))}
      </ul>
    </div>
  );
}

/**
 * What a ready analysis says. The text comes from what customers wrote, so
 * every field is plain text: no markdown, no links.
 */
function AnalysisContent({ analysis }: { analysis: WorkPreAnalysis }) {
  const { t } = useLocale();
  return (
    <div className="min-w-0 space-y-2 [overflow-wrap:anywhere]">
      {analysis.summary ? (
        <p className="text-sm whitespace-pre-wrap">{analysis.summary}</p>
      ) : null}
      {analysis.module ? (
        <p className="text-xs">
          <span className="text-muted-foreground">
            {t("work.code_map.module")}:
          </span>{" "}
          {analysis.module.name}
        </p>
      ) : null}
      {analysis.files.length ? (
        <div className="space-y-1">
          <p className="text-muted-foreground text-xs font-medium">
            {t("work.pre_analysis.files")}
          </p>
          <div className="flex flex-wrap gap-1">
            {analysis.files.map((file) => (
              <code
                key={file}
                className="bg-muted rounded px-1.5 py-0.5 font-mono text-xs"
              >
                {file}
              </code>
            ))}
          </div>
        </div>
      ) : null}
      {analysis.acceptance.length ? (
        <div className="space-y-1">
          <p className="text-muted-foreground text-xs font-medium">
            {t("work.pre_analysis.acceptance")}
          </p>
          <ul className="space-y-0.5 text-sm">
            {analysis.acceptance.map((item, index) => (
              <li key={index} className="flex items-start gap-1.5">
                <Square
                  aria-hidden
                  className="text-muted-foreground mt-0.5 size-3.5 shrink-0"
                />
                <span className="min-w-0">{item}</span>
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      <List
        title={t("work.pre_analysis.questions")}
        items={analysis.questions}
      />
      <Estimate analysis={analysis} />
    </div>
  );
}

/** The state of an analysis that has no content to show. */
function AnalysisState({ analysis }: { analysis: WorkPreAnalysis }) {
  const { t } = useLocale();
  switch (analysis.status) {
    case "pending":
      return (
        <p className="text-muted-foreground flex items-center gap-1.5 text-sm">
          <Loader2 className="size-3.5 animate-spin" />
          {t("work.pre_analysis.pending")}
        </p>
      );
    case "failed":
      return (
        <p className="text-muted-foreground text-sm">
          {t(preAnalysisReasonKey(analysis.reason))}
        </p>
      );
    case "rejected":
      return (
        <p className="text-muted-foreground text-sm">
          {t("work.pre_analysis.rejected")}
        </p>
      );
    default:
      return null;
  }
}

function EditDialog({
  conversation,
  project,
  analysis,
  onClose,
}: {
  conversation: string;
  project: string;
  analysis: WorkPreAnalysis;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const edit = useEditPreAnalysis(conversation, project);
  const map = useCodeMap(project, Boolean(project));
  const [summary, setSummary] = useState(analysis.summary);
  const [module, setModule] = useState(analysis.module?.uuid ?? NONE);
  const [files, setFiles] = useState(analysis.files.join("\n"));
  const [acceptance, setAcceptance] = useState(analysis.acceptance.join("\n"));
  const [questions, setQuestions] = useState(analysis.questions.join("\n"));
  const fileList = lines(files);
  const acceptanceList = lines(acceptance);
  const questionList = lines(questions);
  const valid =
    Boolean(summary.trim()) &&
    summary.trim().length <= SUMMARY_MAX &&
    !tooLong(fileList) &&
    !tooLong(acceptanceList) &&
    !tooLong(questionList);
  // The chosen module is there also before the map has loaded.
  const modules = map.data?.modules ?? [];
  const current = analysis.module;
  const choices =
    current && !modules.some((item) => item.uuid === current.uuid)
      ? [current, ...modules]
      : modules;

  const field = (
    id: string,
    label: string,
    value: string,
    items: string[],
    onChange: (value: string) => void,
    mono = false,
  ) => (
    <div className="space-y-1">
      <Label htmlFor={id}>{label}</Label>
      <Textarea
        id={id}
        value={value}
        rows={4}
        className={mono ? "font-mono text-xs" : undefined}
        onChange={(event) => onChange(event.target.value)}
      />
      <p
        className={
          tooLong(items)
            ? "text-destructive text-xs"
            : "text-muted-foreground text-xs"
        }
      >
        {t("work.pre_analysis.edit.lines_hint", {
          max: ITEMS_MAX,
          length: ITEM_MAX,
        })}
      </p>
    </div>
  );

  return (
    <AppDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t("work.pre_analysis.edit.title")}
      description={t("work.pre_analysis.edit.description")}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button
            type="submit"
            form="pre-analysis-edit"
            disabled={!valid || edit.isPending}
          >
            {t("work.pre_analysis.edit.save")}
          </Button>
        </>
      }
    >
      <form
        id="pre-analysis-edit"
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (!valid) return;
          // Without the code map the module is kept as it is.
          const moduleUuid = map.on
            ? module === NONE
              ? null
              : module
            : (analysis.module?.uuid ?? null);
          edit.mutate(
            {
              summary: summary.trim(),
              module_uuid: moduleUuid,
              files: fileList,
              acceptance: acceptanceList,
              questions: questionList,
            },
            {
              onSuccess: () => {
                appToast.success(t("work.pre_analysis.edit.saved"));
                onClose();
              },
            },
          );
        }}
      >
        <div className="space-y-1">
          <Label htmlFor="pre-analysis-summary">
            {t("work.pre_analysis.summary")}
          </Label>
          <Textarea
            id="pre-analysis-summary"
            value={summary}
            rows={5}
            maxLength={SUMMARY_MAX}
            autoFocus
            onChange={(event) => setSummary(event.target.value)}
          />
        </div>
        {map.on ? (
          <div className="space-y-1">
            <Label htmlFor="pre-analysis-module">
              {t("work.code_map.module")}
            </Label>
            <Select value={module} onValueChange={setModule}>
              <SelectTrigger id="pre-analysis-module" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE}>
                  {t("work.code_map.no_module")}
                </SelectItem>
                {choices.map((item) => (
                  <SelectItem key={item.uuid} value={item.uuid}>
                    {item.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        ) : null}
        {field(
          "pre-analysis-files",
          t("work.pre_analysis.files"),
          files,
          fileList,
          setFiles,
          true,
        )}
        {field(
          "pre-analysis-acceptance",
          t("work.pre_analysis.acceptance"),
          acceptance,
          acceptanceList,
          setAcceptance,
        )}
        {field(
          "pre-analysis-questions",
          t("work.pre_analysis.questions"),
          questions,
          questionList,
          setQuestions,
        )}
        {edit.isError ? (
          <p role="alert" className="text-destructive text-sm">
            {t(preAnalysisErrorKey(edit.error))}
          </p>
        ) : null}
      </form>
    </AppDialog>
  );
}

/**
 * The AI pre-analysis of the request of a conversation (CF-293), in its
 * project panel. Nothing is shown while the project has it off and there is
 * none.
 */
export function RequestPreAnalysis({
  conversation,
  project,
}: {
  conversation: string;
  project: string;
}) {
  const { t } = useLocale();
  const query = useRequestPreAnalysis(conversation, project);
  const generate = useGeneratePreAnalysis(conversation, project);
  const reject = useRejectPreAnalysis(conversation, project);
  const [editing, setEditing] = useState(false);
  const [rejecting, setRejecting] = useState(false);
  const [replacing, setReplacing] = useState(false);
  const data = query.data;
  if (!data || (!data.enabled && !data.analysis)) return null;
  const analysis = data.analysis;
  const status = analysis?.status;
  const mayGenerate = data.can_edit && data.enabled && status !== "pending";
  const run = () =>
    generate.mutate(undefined, {
      onSuccess: (result) => {
        if (result.status === "failed") {
          appToast.error(t(preAnalysisReasonKey(result.reason)));
        } else {
          appToast.success(t("work.pre_analysis.generated"));
        }
      },
      onSettled: () => setReplacing(false),
    });

  return (
    <div className="space-y-2 rounded-md border p-2" aria-live="polite">
      <div className="flex items-center gap-1.5">
        <Sparkles className="text-muted-foreground size-3.5 shrink-0" />
        <h4 className="text-xs font-medium">{t("work.pre_analysis.title")}</h4>
        {analysis?.edited && status === "ready" ? (
          <Badge variant="secondary" className="font-normal">
            {t("work.pre_analysis.edited")}
          </Badge>
        ) : null}
      </div>
      {generate.isPending ? (
        <p className="text-muted-foreground flex items-center gap-1.5 text-sm">
          <Loader2 className="size-3.5 animate-spin" />
          {t("work.pre_analysis.generating")}
        </p>
      ) : !analysis ? (
        <p className="text-muted-foreground text-sm">
          {t("work.pre_analysis.none")}
        </p>
      ) : status === "ready" ? (
        <AnalysisContent analysis={analysis} />
      ) : (
        <AnalysisState analysis={analysis} />
      )}
      {data.can_edit && !generate.isPending ? (
        <div className="flex flex-wrap gap-1">
          {status === "ready" ? (
            <>
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => setEditing(true)}
              >
                <Pencil className="size-3.5" />
                {t("work.pre_analysis.edit.action")}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="text-destructive"
                onClick={() => setRejecting(true)}
              >
                <X className="size-3.5" />
                {t("work.pre_analysis.reject.action")}
              </Button>
            </>
          ) : null}
          {mayGenerate ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => (status === "ready" ? setReplacing(true) : run())}
            >
              <RefreshCw className="size-3.5" />
              {t(
                !analysis
                  ? "work.pre_analysis.make"
                  : status === "failed"
                    ? "work.pre_analysis.try_again"
                    : "work.pre_analysis.make_again",
              )}
            </Button>
          ) : null}
        </div>
      ) : null}
      {editing && analysis ? (
        <EditDialog
          conversation={conversation}
          project={project}
          analysis={analysis}
          onClose={() => setEditing(false)}
        />
      ) : null}
      <ConfirmDialog
        open={rejecting}
        title={t("work.pre_analysis.reject.title")}
        description={t("work.pre_analysis.reject.description")}
        confirmLabel={t("work.pre_analysis.reject.action")}
        variant="destructive"
        isPending={reject.isPending}
        onCancel={() => setRejecting(false)}
        onConfirm={() =>
          reject.mutate(undefined, {
            onSuccess: () =>
              appToast.success(t("work.pre_analysis.reject.done")),
            onSettled: () => setRejecting(false),
          })
        }
      />
      <ConfirmDialog
        open={replacing}
        title={t("work.pre_analysis.replace.title")}
        description={t("work.pre_analysis.replace.description")}
        confirmLabel={t("work.pre_analysis.make_again")}
        isPending={generate.isPending}
        onCancel={() => setReplacing(false)}
        onConfirm={run}
      />
    </div>
  );
}

/**
 * The pre-analyses of the requests behind a task (CF-293), read only. Hidden
 * when there is none or the viewer may not see them.
 */
export function TaskPreAnalysesCard({ task }: { task: string }) {
  const { t } = useLocale();
  const { data } = useTaskPreAnalyses(task);
  if (!data?.items.length) return null;
  return (
    <EntitySectionCard
      title={t("work.pre_analysis.title")}
      badge={data.items.length}
    >
      <ul className="divide-y">
        {data.items.map(({ request, analysis }) => (
          <li
            key={analysis.uuid}
            className="space-y-2 py-3 first:pt-0 last:pb-0"
          >
            <div className="flex min-w-0 items-center gap-2">
              <Link
                href={`${routes.cms.inbox}?c=${request.uuid}`}
                className="min-w-0 truncate text-sm font-medium hover:underline"
              >
                <span className="text-muted-foreground tabular-nums">
                  #{request.number}
                </span>{" "}
                {request.subject || t("work.requests.no_subject")}
              </Link>
              {analysis.edited && analysis.status === "ready" ? (
                <Badge variant="secondary" className="shrink-0 font-normal">
                  {t("work.pre_analysis.edited")}
                </Badge>
              ) : null}
            </div>
            {analysis.status === "ready" ? (
              <AnalysisContent analysis={analysis} />
            ) : (
              <AnalysisState analysis={analysis} />
            )}
          </li>
        ))}
      </ul>
    </EntitySectionCard>
  );
}
