import type {
  WorkAutomation,
  WorkAutomationAction,
  WorkAutomationCondition,
  WorkAutomationInput,
  WorkAutomationTrigger,
} from "@/features/work/types";

/** Triggers a person can choose. */
export const AUTOMATION_TRIGGERS: WorkAutomationTrigger[] = [
  "work.task.label_added",
  "work.task.created",
  "work.task.status_changed",
  "work.task.assignee_changed",
  "work.task.priority_changed",
  "work.task.dates_changed",
  "work.task.updated",
  "work.task.external",
];

/** What a linked git repository reports (TMS-56). */
export const EXTERNAL_EVENTS = [
  "branch.created",
  "pull_request.opened",
  "pull_request.merged",
];

type Operator = NonNullable<WorkAutomationCondition["operator"]>;
type FieldKind =
  | "label"
  | "status"
  | "category"
  | "priority"
  | "person"
  | "number"
  | "text"
  | "boolean"
  | "event";

const NUMBER: Operator[] = [
  "lte",
  "gte",
  "eq",
  "lt",
  "gt",
  "exists",
  "not_exists",
];

/** What a condition can test on the screen; the first operator is the default. */
export const AUTOMATION_FIELDS: Record<
  string,
  { kind: FieldKind; operators: Operator[] }
> = {
  added_labels: { kind: "label", operators: ["contains", "not_contains"] },
  labels: { kind: "label", operators: ["contains", "not_contains"] },
  status: { kind: "status", operators: ["eq", "neq"] },
  status_category: { kind: "category", operators: ["eq", "neq"] },
  priority: { kind: "priority", operators: ["eq", "neq"] },
  assignee: {
    kind: "person",
    operators: ["exists", "not_exists", "eq", "neq"],
  },
  due_in_days: { kind: "number", operators: NUMBER },
  story_points: { kind: "number", operators: NUMBER },
  title: { kind: "text", operators: ["contains", "not_contains", "eq"] },
  is_subtask: { kind: "boolean", operators: ["eq"] },
  "external.name": { kind: "event", operators: ["eq", "neq"] },
};

export const AUTOMATION_ACTIONS: WorkAutomationAction["type"][] = [
  "assign_user",
  "set_status",
  "set_priority",
  "add_label",
  "remove_label",
  "add_comment",
  "notify",
];

export const AUTOMATION_LIMITS = { name: 120, actions: 10, text: 2000 };

/** What the form of an action asks for. */
export const actionNeeds = (type: WorkAutomationAction["type"]) => ({
  person: type === "assign_user" || type === "notify",
  text: type === "add_comment" || type === "notify",
  item:
    type === "set_status"
      ? ("status" as const)
      : type === "set_priority"
        ? ("priority" as const)
        : type === "add_label" || type === "remove_label"
          ? ("label" as const)
          : null,
});

export const needsValue = (operator: Operator) =>
  operator !== "exists" && operator !== "not_exists";

/** Keeps the inputs of a row together when another row is removed. */
let lastKey = 0;
const nextKey = () => ++lastKey;

export type ConditionRow = {
  key: number;
  field: string;
  operator: Operator;
  value: string;
};
export type ActionRow = {
  key: number;
  type: WorkAutomationAction["type"];
  value: string;
  content: string;
  person: string;
};
export type AutomationDraft = {
  name: string;
  trigger: WorkAutomationTrigger;
  match: "all" | "any";
  /** Null for conditions the form cannot show; they are kept as they are. */
  conditions: ConditionRow[] | null;
  actions: ActionRow[];
  enabled: boolean;
};

export const newCondition = (field: string): ConditionRow => ({
  key: nextKey(),
  field,
  operator: AUTOMATION_FIELDS[field]?.operators[0] ?? "eq",
  value: AUTOMATION_FIELDS[field]?.kind === "boolean" ? "true" : "",
});

export const newAction = (type: WorkAutomationAction["type"]): ActionRow => ({
  key: nextKey(),
  type,
  value: "",
  content: "",
  person: "",
});

/** "When a label is added, assign it": the most common rule, to fill in. */
export const emptyDraft = (): AutomationDraft => ({
  name: "",
  trigger: "work.task.label_added",
  match: "all",
  conditions: [newCondition("added_labels")],
  actions: [newAction("assign_user")],
  enabled: true,
});

/** The rows of a condition, or null when it is nested or uses other fields. */
export function conditionRows(
  condition: WorkAutomationCondition,
): ConditionRow[] | null {
  const items = condition.field
    ? [condition]
    : (condition.all ?? condition.any ?? []);
  const rows: ConditionRow[] = [];
  for (const { field, operator, value } of items) {
    const known = field ? AUTOMATION_FIELDS[field] : undefined;
    if (!field || !operator || !known?.operators.includes(operator))
      return null;
    if (Array.isArray(value)) return null;
    rows.push({
      key: nextKey(),
      field,
      operator,
      value: value === undefined || value === null ? "" : String(value),
    });
  }
  return rows;
}

export function toDraft(rule: WorkAutomation): AutomationDraft {
  return {
    name: rule.name,
    trigger: rule.trigger,
    match: rule.conditions.any ? "any" : "all",
    conditions: conditionRows(rule.conditions),
    actions: rule.actions.map((action) => ({
      key: nextKey(),
      type: action.type,
      value: action.value ?? "",
      content: action.content ?? "",
      person: actionNeeds(action.type).person ? (action.target_uuid ?? "") : "",
    })),
    enabled: rule.enabled,
  };
}

function toCondition({
  field,
  operator,
  value,
}: ConditionRow): WorkAutomationCondition {
  if (!needsValue(operator)) return { field, operator };
  const kind = AUTOMATION_FIELDS[field]?.kind;
  return {
    field,
    operator,
    value:
      kind === "number"
        ? Number(value)
        : kind === "boolean"
          ? value === "true"
          : value.trim(),
  };
}

export function toInput(
  draft: AutomationDraft,
  kept?: WorkAutomationCondition,
): WorkAutomationInput {
  const rows = draft.conditions?.map(toCondition);
  return {
    name: draft.name.trim(),
    trigger: draft.trigger,
    // An empty `any` never holds; without rows the rule has no condition.
    conditions: rows
      ? draft.match === "any" && rows.length
        ? { any: rows }
        : { all: rows }
      : (kept ?? { all: [] }),
    actions: draft.actions.map(({ type, value, content, person }) => {
      const needs = actionNeeds(type);
      return {
        type,
        ...(needs.item ? { value } : {}),
        ...(needs.text ? { content: content.trim() } : {}),
        ...(needs.person ? { target_uuid: person } : {}),
      };
    }),
    enabled: draft.enabled,
  };
}

/** The first thing that is missing, as a translation key, or null. */
export function draftProblem(draft: AutomationDraft): string | null {
  if (!draft.name.trim()) return "work.automations.validation.name";
  for (const { field, operator, value } of draft.conditions ?? []) {
    if (!needsValue(operator)) continue;
    const number = AUTOMATION_FIELDS[field]?.kind === "number";
    if (!value.trim() || (number && !Number.isFinite(Number(value))))
      return "work.automations.validation.condition";
  }
  if (!draft.actions.length) return "work.automations.validation.actions";
  for (const { type, value, content, person } of draft.actions) {
    const needs = actionNeeds(type);
    if (
      (needs.item && !value) ||
      (needs.text && !content.trim()) ||
      (needs.person && !person)
    )
      return "work.automations.validation.action";
  }
  return null;
}

const BY_DETAIL: Record<string, string> = {
  no_access: "work.automations.errors.no_access",
  not_found: "work.automations.errors.not_found",
  too_many: "work.automations.errors.too_many",
};

/** The text for a refused rule; field problems come from the API in English. */
export function automationErrorKey(
  details: readonly { code?: string }[],
): string | null {
  for (const { code } of details) {
    const known = code ? BY_DETAIL[code] : undefined;
    if (known) return known;
  }
  return null;
}
