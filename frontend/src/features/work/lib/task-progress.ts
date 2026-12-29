type Progress = { total: number; done: number; cancelled: number };

/** What a request says about its tasks (TMS-51). */
export type TaskProgressState = "none" | "open" | "done" | "cancelled";

/** `done` when nothing is left to do and at least one task was done. */
export function taskProgressState({
  total,
  done,
  cancelled,
}: Progress): TaskProgressState {
  if (!total) return "none";
  if (done + cancelled < total) return "open";
  return done ? "done" : "cancelled";
}
