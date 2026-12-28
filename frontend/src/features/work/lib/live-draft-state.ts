/** The text a task has now, as far as this page knows. */
export type SavedText = { text: string; version: number };

export type LiveState = {
  /** The text is there and may be edited. */
  ready: boolean;
  online: boolean;
  /** The person may not edit the text any more. */
  denied: boolean;
  /** Names of the other people in the text. */
  others: string[];
  /** The saved text the draft goes back to; null while there is no draft. */
  base: string | null;
  /** The version of the task that had `base`. */
  version: number;
  /** What the editor made of `base`: as long as it says this, nothing changed. */
  written: string | null;
};

/**
 * Whether the draft has to be filled from the saved text: it is new, or the
 * text was changed somewhere else and nobody has written here since.
 */
export function needsText(
  state: Pick<LiveState, "base" | "version" | "written">,
  saved: SavedText,
  markdown: string,
): boolean {
  if (state.base === null) return true;
  return isOutdated(state, saved) && markdown === state.written;
}

/** Whether the task got another text than the one the draft started from. */
export const isOutdated = (
  state: Pick<LiveState, "base" | "version">,
  saved: SavedText,
) => saved.version > state.version && saved.text !== state.base;
