"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  Bot,
  FileText,
  PencilLine,
  PowerOff,
  RotateCcw,
  Save,
} from "lucide-react";
import { useMemo, useState } from "react";

import { EntitySectionCard } from "@/components/entity";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import Link from "next/link";

import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Slider } from "@/components/ui/slider";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { routes } from "@/config/routes";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

import { activityKey, agentKey } from "../hooks/use-agent-channels";
import { aiErrorMessage, isConflict } from "../lib/errors";
import {
  aiSettingsService,
  type AIAgentConfig,
  type AIAgentMode,
} from "../services/ai-settings.service";
import { QueryState, SettingRow, TagInput } from "./parts";
import { TestChatPanel } from "./test-chat-panel";
import type { AISettingsTabProps } from "./tab-registry";
import { ReportUnsavedTab } from "./unsaved-tab";

const MODES: { value: AIAgentMode; icon: typeof Bot }[] = [
  { value: "off", icon: PowerOff },
  { value: "summary", icon: FileText },
  { value: "draft", icon: PencilLine },
  { value: "autonomous", icon: Bot },
];

/** Seconds; the server applies it when the setting is missing (MCF-7). */
const DEFAULT_REPLY_WAIT_LIMIT = 60;

export { agentKey };

/**
 * "Cevaplama" tab (CF-64, CF-263): who answers the customer (mode), how the
 * agent talks, when a person takes over; confidence, categories and triage
 * are fine tuning. Channels are switched on the "Durum" tab. The config
 * endpoint has no server-side revision check, so the form re-reads the
 * revision right before saving and asks before overwriting someone else's
 * change.
 */
export function AgentTab({ slug, canWrite, canRun }: AISettingsTabProps) {
  const { t } = useLocale();
  const qc = useQueryClient();
  const query = useQuery({
    queryKey: agentKey(slug),
    queryFn: () => aiSettingsService.agent(slug),
  });
  const [form, setForm] = useState<AIAgentConfig | null>(null);
  const [baseRevision, setBaseRevision] = useState(0);
  const [stale, setStale] = useState<number | null>(null);
  const [saving, setSaving] = useState(false);

  // First load seeds the editable copy (state adjusted during render).
  if (query.data && form === null) {
    setForm(query.data.config);
    setBaseRevision(query.data.revision);
  }

  const dirty = useMemo(
    () =>
      form !== null &&
      query.data !== undefined &&
      JSON.stringify(form) !== JSON.stringify(query.data.config),
    [form, query.data],
  );

  if (!form) {
    return (
      <QueryState
        loading={query.isLoading}
        error={query.isError}
        onRetry={() => void query.refetch()}
      />
    );
  }

  const set = <K extends keyof AIAgentConfig>(
    key: K,
    value: AIAgentConfig[K],
  ) => setForm((prev) => (prev ? { ...prev, [key]: value } : prev));
  const readOnly = !canWrite;

  const reload = async () => {
    const fresh = await qc.fetchQuery({
      queryKey: agentKey(slug),
      queryFn: () => aiSettingsService.agent(slug),
    });
    setForm(fresh.config);
    setBaseRevision(fresh.revision);
    setStale(null);
  };

  const save = async (force = false) => {
    if (!form) return;
    setSaving(true);
    try {
      if (!force) {
        const current = await aiSettingsService.agent(slug);
        if (current.revision !== baseRevision) {
          setStale(current.revision);
          return;
        }
      }
      const saved = await aiSettingsService.saveAgent(slug, form);
      qc.setQueryData(agentKey(slug), saved);
      setForm(saved.config);
      setBaseRevision(saved.revision);
      setStale(null);
      void qc.invalidateQueries({ queryKey: activityKey(slug) });
      appToast.success(t("ai_settings.agent.saved"));
    } catch (error) {
      if (isConflict(error)) setStale(baseRevision + 1);
      else appToast.error(aiErrorMessage(error, t));
    } finally {
      setSaving(false);
    }
  };

  const activeWithoutChannels =
    (form.mode !== "off" || form.triage_enabled) && form.channels.length === 0;

  return (
    <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_24rem]">
      <ReportUnsavedTab dirty={dirty && !readOnly} />
      <div className="min-w-0 space-y-6">
        {stale !== null && (
          <Alert variant="destructive">
            <AlertTriangle className="size-4" />
            <AlertTitle>{t("ai_settings.conflict.title")}</AlertTitle>
            <AlertDescription className="space-y-3">
              <p>{t("ai_settings.agent.conflict_description")}</p>
              <div className="flex flex-wrap gap-2">
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => void reload()}
                >
                  <RotateCcw className="size-4" />
                  {t("ai_settings.conflict.reload")}
                </Button>
                <Button
                  size="sm"
                  variant="destructive"
                  onClick={() => void save(true)}
                >
                  {t("ai_settings.conflict.overwrite")}
                </Button>
              </div>
            </AlertDescription>
          </Alert>
        )}

        <Card>
          <CardHeader>
            <CardTitle className="text-base">
              {t("ai_settings.agent.mode_title")}
            </CardTitle>
            <p className="text-muted-foreground text-sm">
              {t("ai_settings.agent.mode_hint")}
            </p>
          </CardHeader>
          <CardContent>
            <RadioGroup
              value={form.mode}
              onValueChange={(value) => set("mode", value as AIAgentMode)}
              disabled={readOnly}
              aria-label={t("ai_settings.agent.mode_title")}
              className="grid gap-3 sm:grid-cols-2"
            >
              {MODES.map(({ value, icon: Icon }) => {
                const id = `ai-mode-${value}`;
                const selected = form.mode === value;
                return (
                  <Label
                    key={value}
                    htmlFor={id}
                    className={cn(
                      "hover:bg-muted/50 flex cursor-pointer items-start gap-3 rounded-lg border p-4 font-normal transition-colors",
                      selected && "border-foreground/60 bg-muted/40",
                      readOnly && "cursor-default",
                    )}
                  >
                    <RadioGroupItem id={id} value={value} className="mt-0.5" />
                    <span className="min-w-0 space-y-1">
                      <span className="flex items-center gap-2 text-sm font-medium">
                        <Icon className="size-4" />
                        {t(`ai_settings.agent.mode.${value}`)}
                      </span>
                      <span className="text-muted-foreground block text-xs leading-relaxed">
                        {t(`ai_settings.agent.mode.${value}_hint`)}
                      </span>
                    </span>
                  </Label>
                );
              })}
            </RadioGroup>
            {activeWithoutChannels && (
              <Alert className="mt-4">
                <AlertTriangle className="size-4" />
                <AlertDescription>
                  <p>
                    {t("ai_settings.agent.channels_empty_warning")}{" "}
                    <Link
                      href={`${routes.cms.settings.ai}?tab=overview`}
                      className="text-foreground underline underline-offset-4"
                    >
                      {t("ai_settings.agent.channels_link")}
                    </Link>
                  </p>
                </AlertDescription>
              </Alert>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">
              {t("ai_settings.agent.voice_title")}
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-6">
            <SettingRow
              label={t("ai_settings.agent.persona")}
              hint={t("ai_settings.agent.persona_hint")}
              htmlFor="ai-persona"
            >
              <Textarea
                id="ai-persona"
                rows={5}
                maxLength={3000}
                value={form.persona}
                disabled={readOnly}
                placeholder={t("ai_settings.agent.persona_placeholder")}
                onChange={(event) => set("persona", event.target.value)}
              />
              <p className="text-muted-foreground text-end text-xs tabular-nums">
                {form.persona.length}/3000
              </p>
            </SettingRow>

            <div className="grid gap-4 sm:grid-cols-2">
              <SettingRow
                label={t("ai_settings.agent.locale")}
                hint={t("ai_settings.agent.locale_hint")}
                htmlFor="ai-locale"
              >
                <Select
                  value={form.locale}
                  disabled={readOnly}
                  onValueChange={(value) =>
                    set("locale", value as AIAgentConfig["locale"])
                  }
                >
                  <SelectTrigger id="ai-locale" className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="tr">
                      {t("ai_settings.locale.tr")}
                    </SelectItem>
                    <SelectItem value="en">
                      {t("ai_settings.locale.en")}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </SettingRow>
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle className="text-base">
              {t("ai_settings.agent.handoff_title")}
            </CardTitle>
          </CardHeader>
          <CardContent className="space-y-6">
            <SettingRow
              label={t("ai_settings.agent.handoff")}
              hint={t("ai_settings.agent.handoff_hint")}
              htmlFor="ai-handoff"
            >
              <TagInput
                id="ai-handoff"
                value={form.handoff_keywords}
                onChange={(next) => set("handoff_keywords", next)}
                placeholder={t("ai_settings.agent.handoff_placeholder")}
                max={30}
                disabled={readOnly}
              />
            </SettingRow>
            <SettingRow
              label={t("ai_settings.agent.hours")}
              hint={t("ai_settings.agent.hours_hint")}
            >
              <div className="flex items-center gap-3">
                <Switch
                  id="ai-business-hours-only"
                  checked={form.business_hours_only}
                  disabled={readOnly}
                  onCheckedChange={(checked) =>
                    set("business_hours_only", checked)
                  }
                />
                <Label htmlFor="ai-business-hours-only" className="font-normal">
                  {t("ai_settings.agent.business_hours_only")}
                </Label>
              </div>
              <p className="text-muted-foreground text-xs">
                {t("ai_settings.agent.hours_source")}{" "}
                <Link
                  href={`${routes.cms.settings.sla}?tab=hours`}
                  className="text-foreground underline underline-offset-4"
                >
                  {t("ai_settings.agent.hours_source_link")}
                </Link>
              </p>
            </SettingRow>
          </CardContent>
        </Card>

        <EntitySectionCard
          title={t("ai_settings.agent.fine_title")}
          collapsible
          defaultOpen={false}
        >
          <div className="space-y-6">
            <SettingRow
              label={t("ai_settings.agent.confidence")}
              hint={t("ai_settings.agent.confidence_hint")}
            >
              <div className="flex items-center gap-4">
                <Slider
                  min={0.5}
                  max={1}
                  step={0.01}
                  value={[form.confidence_threshold]}
                  disabled={readOnly}
                  aria-label={t("ai_settings.agent.confidence")}
                  onValueChange={([value]) =>
                    set("confidence_threshold", Math.round(value * 100) / 100)
                  }
                  className="flex-1"
                />
                <span className="w-12 text-end text-sm font-medium tabular-nums">
                  %{Math.round(form.confidence_threshold * 100)}
                </span>
              </div>
            </SettingRow>

            <SettingRow
              label={t("ai_settings.agent.wait_limit")}
              hint={t("ai_settings.agent.wait_limit_hint")}
            >
              <div className="flex items-center gap-4">
                <Slider
                  min={10}
                  max={600}
                  step={10}
                  value={[
                    form.reply_wait_limit_seconds || DEFAULT_REPLY_WAIT_LIMIT,
                  ]}
                  disabled={readOnly}
                  aria-label={t("ai_settings.agent.wait_limit")}
                  onValueChange={([value]) =>
                    set("reply_wait_limit_seconds", value)
                  }
                  className="flex-1"
                />
                <span className="w-16 text-end text-sm font-medium tabular-nums">
                  {t("ai_settings.agent.wait_limit_value", {
                    seconds:
                      form.reply_wait_limit_seconds || DEFAULT_REPLY_WAIT_LIMIT,
                  })}
                </span>
              </div>
            </SettingRow>

            <SettingRow
              label={t("ai_settings.agent.categories")}
              hint={t("ai_settings.agent.categories_hint")}
              htmlFor="ai-categories"
            >
              <TagInput
                id="ai-categories"
                value={form.categories}
                onChange={(next) => set("categories", next)}
                placeholder={t("ai_settings.agent.categories_placeholder")}
                max={50}
                disabled={readOnly}
              />
            </SettingRow>

            <div className="flex items-start justify-between gap-4">
              <div className="space-y-1">
                <Label htmlFor="ai-triage">
                  {t("ai_settings.agent.triage")}
                </Label>
                <p className="text-muted-foreground text-xs">
                  {t("ai_settings.agent.triage_hint")}
                </p>
              </div>
              <Switch
                id="ai-triage"
                checked={form.triage_enabled}
                disabled={readOnly}
                onCheckedChange={(checked) => set("triage_enabled", checked)}
              />
            </div>
          </div>
        </EntitySectionCard>

        {canWrite && (
          <div className="bg-background/95 sticky bottom-0 z-10 -mx-1 flex flex-wrap items-center justify-end gap-2 border-t px-1 py-3 backdrop-blur">
            {dirty && (
              <span className="text-muted-foreground me-auto text-xs">
                {t("ai_settings.unsaved")}
              </span>
            )}
            <Button
              variant="outline"
              disabled={!dirty || saving}
              onClick={() => {
                if (query.data) setForm(query.data.config);
              }}
            >
              {t("ai_settings.discard")}
            </Button>
            <Button disabled={!dirty || saving} onClick={() => void save()}>
              <Save className="size-4" />
              {saving ? t("ai_settings.saving") : t("ai_settings.save")}
            </Button>
          </div>
        )}
      </div>
      <div className="min-w-0">
        <TestChatPanel slug={slug} canRun={canRun} locale={form.locale} />
      </div>
    </div>
  );
}
