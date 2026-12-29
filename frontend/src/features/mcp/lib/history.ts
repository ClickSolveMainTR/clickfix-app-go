/**
 * Agent history (TMS-71): how one recorded MCP tool call is shown. Pure
 * helpers, so they are tested without the browser.
 */

export type HistoryTone = "success" | "warning" | "danger" | "secondary";

/** Results the MCP server records (`modules/mcp/tools.go` outcomes). */
export const HISTORY_RESULTS = [
  "ok",
  "approval_required",
  "not_allowed",
  "invalid_arguments",
  "error",
] as const;

export type HistoryResult = (typeof HISTORY_RESULTS)[number];

/** Badge tone of a result; unknown results stay neutral. */
export function resultTone(result: string): HistoryTone {
  switch (result) {
    case "ok":
      return "success";
    case "approval_required":
      return "warning";
    case "not_allowed":
    case "error":
      return "danger";
    default:
      return "secondary";
  }
}

/** The i18n key of a result label; unknown results use the generic one. */
export function resultKey(result: string): string {
  return (HISTORY_RESULTS as readonly string[]).includes(result)
    ? `mcp.history.result.${result}`
    : "mcp.history.result.other";
}

/**
 * One line of the arguments a call was made with. They were masked when the
 * call was recorded; long values are cut here again so a row stays short.
 */
export function argumentsLine(args: unknown, max = 120): string {
  if (!args || typeof args !== "object" || Array.isArray(args)) return "";
  const parts = Object.entries(args as Record<string, unknown>)
    .filter(([, v]) => v !== null && v !== undefined && v !== "")
    .map(
      ([k, v]) =>
        `${k}: ${typeof v === "object" ? JSON.stringify(v) : String(v)}`,
    );
  const line = parts.join(", ");
  return line.length > max ? `${line.slice(0, max - 1)}…` : line;
}
