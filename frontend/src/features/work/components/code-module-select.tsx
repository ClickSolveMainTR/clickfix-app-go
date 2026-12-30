"use client";

import { EntitySectionCard } from "@/components/entity";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  useCodeMap,
  useRequestCodeModule,
  useSetRequestCodeModule,
  useSetTaskCodeModule,
  useTaskCodeModule,
} from "@/features/work/hooks/use-code-map";
import type { WorkCodeModule } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

const NONE = "none";

function ModuleSelect({
  id,
  size,
  current,
  modules,
  disabled,
  onChange,
}: {
  id: string;
  size?: "sm";
  current: WorkCodeModule | null;
  modules: WorkCodeModule[];
  disabled: boolean;
  onChange: (module: string | null) => void;
}) {
  const { t } = useLocale();
  // The chosen module is there also before the map has loaded.
  const items =
    current && !modules.some((module) => module.uuid === current.uuid)
      ? [current, ...modules]
      : modules;
  return (
    <Select
      value={current?.uuid ?? NONE}
      disabled={disabled}
      onValueChange={(next) => onChange(next === NONE ? null : next)}
    >
      <SelectTrigger
        id={id}
        size={size}
        className="w-full min-w-0"
        aria-label={t("work.code_map.module")}
      >
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={NONE}>{t("work.code_map.no_module")}</SelectItem>
        {items.map((module) => (
          <SelectItem key={module.uuid} value={module.uuid}>
            {module.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

/**
 * The module of a task (CF-292), under its details. Nothing is shown while the
 * organization has the code map off.
 */
export function TaskCodeModuleCard({
  task,
  project,
  archived,
}: {
  task: string;
  /** Empty when the viewer does not see the project. */
  project: string;
  archived: boolean;
}) {
  const { t } = useLocale();
  const query = useTaskCodeModule(task);
  const map = useCodeMap(project, Boolean(project));
  const save = useSetTaskCodeModule(task);
  if (!query.on || !query.data) return null;
  return (
    <EntitySectionCard title={t("work.code_map.module")}>
      <ModuleSelect
        id="task-code-module"
        current={query.data.module}
        modules={map.data?.modules ?? []}
        disabled={!query.data.can_change || archived || save.isPending}
        onChange={(module) => save.mutate(module)}
      />
    </EntitySectionCard>
  );
}

/**
 * The module of the request of a conversation (CF-292), in its project panel.
 * Nothing is shown while the organization has the code map off.
 */
export function RequestCodeModuleField({
  conversation,
  project,
}: {
  conversation: string;
  project: string;
}) {
  const { t } = useLocale();
  const query = useRequestCodeModule(conversation, project);
  const map = useCodeMap(project, Boolean(project));
  const save = useSetRequestCodeModule(conversation, project);
  if (!query.on || !query.data) return null;
  return (
    <div className="grid grid-cols-[5rem_1fr] items-center gap-2">
      <span className="text-muted-foreground text-xs">
        {t("work.code_map.module")}
      </span>
      <ModuleSelect
        id={`request-code-module-${conversation}`}
        size="sm"
        current={query.data.module}
        modules={map.data?.modules ?? []}
        disabled={!query.data.can_change || save.isPending}
        onChange={(module) => save.mutate(module)}
      />
    </div>
  );
}
