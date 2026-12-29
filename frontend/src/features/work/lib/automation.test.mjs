import assert from "node:assert/strict";
import test from "node:test";

import {
  automationErrorKey,
  conditionRows,
  draftProblem,
  emptyDraft,
  toDraft,
  toInput,
} from "./automation.ts";

const person = "6f2f0a4e-9f0e-4a52-8f3e-0d3f0f2f7a11";
const none = "00000000-0000-0000-0000-000000000000";

test("a new rule asks for a name, a label and a person", () => {
  const draft = emptyDraft();
  assert.equal(draftProblem(draft), "work.automations.validation.name");
  draft.name = " Acil ";
  assert.equal(draftProblem(draft), "work.automations.validation.condition");
  draft.conditions[0].value = "Acil";
  assert.equal(draftProblem(draft), "work.automations.validation.action");
  draft.actions[0].person = person;
  assert.equal(draftProblem(draft), null);
  assert.deepEqual(toInput(draft), {
    name: "Acil",
    trigger: "work.task.label_added",
    conditions: {
      all: [{ field: "added_labels", operator: "contains", value: "Acil" }],
    },
    actions: [{ type: "assign_user", target_uuid: person }],
    enabled: true,
  });
});

test("a saved rule goes through the form unchanged", () => {
  const input = {
    name: "Yaklaşan",
    trigger: "work.task.updated",
    conditions: {
      any: [
        { field: "due_in_days", operator: "lte", value: 0 },
        { field: "is_subtask", operator: "eq", value: false },
        { field: "assignee", operator: "not_exists" },
      ],
    },
    actions: [
      { type: "set_priority", value: "Yüksek" },
      { type: "notify", content: "Bak", target_uuid: person },
    ],
    enabled: false,
  };
  const rule = {
    ...input,
    // The API writes an empty person for actions without one.
    actions: [{ ...input.actions[0], target_uuid: none }, input.actions[1]],
  };
  assert.deepEqual(toInput(toDraft(rule)), input);
});

test("without rows there is no condition, also for `any`", () => {
  const draft = { ...emptyDraft(), match: "any", conditions: [] };
  assert.deepEqual(toInput(draft).conditions, { all: [] });
});

test("conditions the form cannot show are kept", () => {
  const nested = { all: [{ any: [] }] };
  assert.equal(conditionRows(nested), null);
  assert.equal(
    conditionRows({ field: "changed_fields", operator: "contains" }),
    null,
  );
  assert.equal(
    conditionRows({ field: "status", operator: "in", value: ["A"] }),
    null,
  );
  const draft = { ...emptyDraft(), conditions: null };
  assert.deepEqual(toInput(draft, nested).conditions, nested);
});

test("a number must be a number", () => {
  const draft = { ...emptyDraft(), name: "x" };
  draft.conditions = [{ field: "due_in_days", operator: "lte", value: "iki" }];
  assert.equal(draftProblem(draft), "work.automations.validation.condition");
});

test("known problems of the API have a text", () => {
  assert.equal(
    automationErrorKey([{ field: "actions.0", code: "no_access" }]),
    "work.automations.errors.no_access",
  );
  assert.equal(automationErrorKey([{ code: "other" }]), null);
});
