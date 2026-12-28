"use client";

import { LexicalCollaboration } from "@lexical/react/LexicalCollaborationContext";
import { CollaborationPlugin } from "@lexical/react/LexicalCollaborationPlugin";
import { useLexicalComposerContext } from "@lexical/react/LexicalComposerContext";
import { useEffect, useRef } from "react";
import type { UndoManager } from "yjs";

import type { LiveDraft } from "@/features/work/lib/live-draft";
import {
  needsText,
  type SavedText,
} from "@/features/work/lib/live-draft-state";
import type { Mention } from "@/features/work/lib/task-text";

const ID = "description";
const COLORS = [
  "#2563eb",
  "#db2777",
  "#059669",
  "#d97706",
  "#7c3aed",
  "#0891b2",
];
const colorOf = (client: number) => COLORS[client % COLORS.length];

/** Where Lexical keeps the undo history of a shared text. */
const UNDO = Symbol.for("@lexical/yjs/UndoManager");

/**
 * Connects the editor to a live draft (TMS-37) and fills the draft from the
 * saved text when it is new or outdated. Only one page at a time does that,
 * since two texts written at once would both stay.
 */
export function LiveDraftPlugin({
  draft,
  saved,
  mentions,
  discards,
  container,
  $write,
  $read,
}: {
  draft: LiveDraft;
  saved: SavedText;
  /** Of the saved text. */
  mentions: Mention[];
  /** Grows by one each time the person throws the draft away. */
  discards: number;
  container: HTMLElement | null;
  $write: (markdown: string) => void;
  $read: () => string;
}) {
  const [editor] = useLexicalComposerContext();
  const cursors = useRef<HTMLElement | null>(null);
  const latest = useRef({ saved, mentions, discards });
  const discarded = useRef(discards);
  const check = useRef<() => void>(() => {});

  useEffect(() => {
    cursors.current = container;
  }, [container]);

  useEffect(() => {
    let asked = false;
    const needed = () =>
      latest.current.discards > discarded.current ||
      needsText(draft.snapshot(), latest.current.saved, editor.read($read));
    const look = () => {
      const { online } = draft.snapshot();
      if (!online) asked = false;
      else if (!asked && needed()) {
        asked = true;
        draft.askTurn();
      }
      const { ready } = draft.snapshot();
      if (editor.isEditable() !== ready) editor.setEditable(ready);
    };
    check.current = look;
    const stops = [
      draft.subscribe(look),
      draft.onTurn((turn) => {
        asked = false;
        if (turn === "go") {
          // Somebody else may have written it since the question.
          if (needed()) {
            const { saved, mentions } = latest.current;
            discarded.current = latest.current.discards;
            // Names first: the other editors know them when the text comes.
            mentions.forEach((one) => draft.people.set(one.uuid, one.name));
            editor.update(() => $write(saved.text), { discrete: true });
            draft.settle(saved.text, saved.version, editor.read($read));
            // Nobody wrote this text, so nobody can undo it.
            (editor as unknown as Record<symbol, UndoManager | undefined>)[
              UNDO
            ]?.clear();
          }
          draft.endTurn();
        }
        look();
      }),
    ];
    look();
    return () => stops.forEach((stop) => stop());
  }, [$read, $write, draft, editor]);

  useEffect(() => {
    latest.current = { saved, mentions, discards };
    check.current();
  }, [saved, mentions, discards]);

  return (
    <LexicalCollaboration>
      <CollaborationPlugin
        id={ID}
        providerFactory={(id, docs) => {
          docs.set(id, draft.doc);
          return draft.lexical;
        }}
        shouldBootstrap={false}
        // The service puts the real name in.
        username="…"
        cursorColor={colorOf(draft.doc.clientID)}
        cursorsContainerRef={cursors}
      />
    </LexicalCollaboration>
  );
}
