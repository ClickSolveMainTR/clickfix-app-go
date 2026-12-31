/**
 * Which autonomous agent job the composer offers as a draft (CF-64,
 * CF-246). Pure so it can be tested without React.
 *
 * - `draft`: the agent's reply waits for review (draft mode).
 * - `handoff` with model text: the agent could not answer safely (low
 *   confidence, no checked source). The text is offered as an unsourced
 *   suggestion the agent must verify; nothing reaches the customer until a
 *   teammate edits and sends it.
 *
 * A teammate's public reply after the job hides it. Bot messages (the
 * handoff notice, auto replies) do not.
 */

export type AgentDraftJob = {
  uuid: string;
  task: string;
  status: string;
  result: Record<string, unknown>;
  created_at: string;
  reason_code?: string;
  outcome?: string;
  customer_notified?: boolean;
};

export type AgentDraftMessage = {
  direction: string;
  private: boolean;
  created_at: string;
  sender: { type: string };
};

export type AgentDraftConversation = {
  last_message_at: string;
  last_message_direction: string;
};

export type AgentDraft = {
  uuid: string;
  text: string;
  confidence: number | null;
  /** Handoff text without a checked source: label it and ask to verify. */
  unsourced: boolean;
};

/** Whether a teammate answered the customer after the job. */
function answeredSince(
  job: AgentDraftJob,
  conversation: AgentDraftConversation,
  messages: readonly AgentDraftMessage[],
): boolean {
  const since = Date.parse(job.created_at);
  if (messages.length > 0)
    return messages.some(
      (m) =>
        m.direction === "out" &&
        !m.private &&
        m.sender.type === "agent" &&
        Date.parse(m.created_at) > since,
    );
  // Messages not loaded: fall back to the conversation summary.
  return (
    conversation.last_message_direction === "out" &&
    Date.parse(conversation.last_message_at) > since
  );
}

/** Why the AI left the latest customer message to the team (CF-263). */
export type AgentNote = {
  reasonCode: string;
  notified: boolean;
  /** The model's brief for the teammate; null when no model wrote it. */
  need: string | null;
  nextStep: string | null;
  handoffReason: string | null;
};

function text(value: unknown): string | null {
  return typeof value === "string" && value.trim() ? value.trim() : null;
}

const NOTED = ["handoff", "partial", "failed"];

export function pickAgentNote(
  jobs: readonly AgentDraftJob[] | undefined,
  conversation: AgentDraftConversation,
  messages: readonly AgentDraftMessage[] = [],
): AgentNote | null {
  const job = jobs?.find((j) => j.task === "reply" && j.status !== "skipped");
  if (!job?.reason_code || !NOTED.includes(job.outcome ?? "")) return null;
  // The handoff notice is an outgoing message too: without the messages it
  // cannot be told apart from a teammate's answer.
  if (messages.length === 0 || answeredSince(job, conversation, messages))
    return null;
  return {
    reasonCode: job.reason_code,
    notified: job.customer_notified ?? false,
    need: text(job.result.need),
    nextStep: text(job.result.next_step),
    handoffReason: text(job.result.handoff_reason),
  };
}

export function pickAgentDraft(
  jobs: readonly AgentDraftJob[] | undefined,
  conversation: AgentDraftConversation,
  messages: readonly AgentDraftMessage[] = [],
): AgentDraft | null {
  // Jobs come newest first: only the latest reply job counts.
  const job = jobs?.find((j) => j.task === "reply" && j.status !== "skipped");
  if (!job || (job.status !== "draft" && job.status !== "handoff")) return null;
  // The sourced part already went to the customer (CF-263): not a draft.
  if (job.reason_code === "partial" && job.customer_notified) return null;
  const reply = job.result.reply;
  if (typeof reply !== "string" || !reply.trim()) return null;
  if (answeredSince(job, conversation, messages)) return null;
  const confidence = job.result.confidence;
  return {
    uuid: job.uuid,
    text: reply.trim(),
    confidence: typeof confidence === "number" ? confidence : null,
    unsourced: job.status === "handoff",
  };
}
