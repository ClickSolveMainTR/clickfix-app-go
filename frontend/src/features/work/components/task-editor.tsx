"use client";

import { CodeHighlightNode, CodeNode } from "@lexical/code";
import {
  AutoFocusExtension,
  HorizontalRuleExtension,
} from "@lexical/extension";
import { HistoryExtension } from "@lexical/history";
import { $createLinkNode, LinkExtension } from "@lexical/link";
import { CheckListExtension, ListExtension } from "@lexical/list";
import {
  $convertFromMarkdownString,
  $convertToMarkdownString,
  CHECK_LIST,
  ELEMENT_TRANSFORMERS,
  HIGHLIGHT,
  MULTILINE_ELEMENT_TRANSFORMERS,
  TEXT_FORMAT_TRANSFORMERS,
  TEXT_MATCH_TRANSFORMERS,
} from "@lexical/markdown";
import { useLexicalComposerContext } from "@lexical/react/LexicalComposerContext";
import { LexicalExtensionComposer } from "@lexical/react/LexicalExtensionComposer";
import { OnChangePlugin } from "@lexical/react/LexicalOnChangePlugin";
import { TablePlugin } from "@lexical/react/LexicalTablePlugin";
import { useLexicalTextEntity } from "@lexical/react/useLexicalTextEntity";
import { DRAG_DROP_PASTE, RichTextExtension } from "@lexical/rich-text";
import { TableCellNode, TableNode, TableRowNode } from "@lexical/table";
import {
  $createTextNode,
  $getRoot,
  $getSelection,
  $isRangeSelection,
  COMMAND_PRIORITY_HIGH,
  configExtension,
  defineExtension,
  type EditorState,
  FORMAT_TEXT_COMMAND,
  KEY_ENTER_COMMAND,
  mergeRegister,
  type TextNode,
} from "lexical";
import { Paperclip } from "lucide-react";
import dynamic from "next/dynamic";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";

import { ContentEditable } from "@/components/editor/editor-ui/content-editable";
import { AutoLinkExtension } from "@/components/editor/extensions/auto-link-extension";
import { MarkdownShortcutsExtension } from "@/components/editor/extensions/markdown-shortcuts-extension";
import {
  $createMentionNode,
  MentionNode,
} from "@/components/editor/nodes/mention-node";
import { CodeHighlightPlugin } from "@/components/editor/plugins/code-highlight-plugin";
import { FloatingLinkEditorPlugin } from "@/components/editor/plugins/floating-link-editor-plugin";
import {
  type ReferenceItem,
  ReferenceMenuPlugin,
  type ReferenceSource,
} from "@/components/editor/plugins/reference-menu-plugin";
import { BlockFormatDropDown } from "@/components/editor/plugins/toolbar/block-format-toolbar-plugin";
import { FormatBulletedList } from "@/components/editor/plugins/toolbar/block-format/format-bulleted-list";
import { FormatCheckList } from "@/components/editor/plugins/toolbar/block-format/format-check-list";
import { FormatCodeBlock } from "@/components/editor/plugins/toolbar/block-format/format-code-block";
import { FormatHeading } from "@/components/editor/plugins/toolbar/block-format/format-heading";
import { FormatNumberedList } from "@/components/editor/plugins/toolbar/block-format/format-numbered-list";
import { FormatParagraph } from "@/components/editor/plugins/toolbar/block-format/format-paragraph";
import { FormatQuote } from "@/components/editor/plugins/toolbar/block-format/format-quote";
import { FontFormatToolbarPlugin } from "@/components/editor/plugins/toolbar/font-format-toolbar-plugin";
import { LinkToolbarPlugin } from "@/components/editor/plugins/toolbar/link-toolbar-plugin";
import { ToolbarPlugin } from "@/components/editor/plugins/toolbar/toolbar-plugin";
import { editorTheme } from "@/components/editor/themes/editor-theme";
import { HR } from "@/components/editor/transformers/markdown-hr-transformer";
import { TABLE } from "@/components/editor/transformers/markdown-table-transformer";
import { validateUrl } from "@/components/editor/utils/url";
import { Button } from "@/components/ui/button";
import { TooltipProvider } from "@/components/ui/tooltip";
import type { LiveDraft } from "@/features/work/lib/live-draft";
import type { SavedText } from "@/features/work/lib/live-draft-state";
import { TASK_LINK } from "@/features/work/components/task-markdown";
import {
  fileHref,
  indentLists,
  markedAt,
  type Mention,
  mentionedIn,
  plainAddresses,
} from "@/features/work/lib/task-text";
import type { WorkTaskAttachment } from "@/features/work/types";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

// What the page can show again: highlight and underline are not Markdown.
const TRANSFORMERS = [
  TABLE,
  HR,
  CHECK_LIST,
  ...ELEMENT_TRANSFORMERS,
  ...MULTILINE_ELEMENT_TRANSFORMERS,
  ...TEXT_FORMAT_TRANSFORMERS.filter((one) => one !== HIGHLIGHT),
  ...TEXT_MATCH_TRANSFORMERS,
];
const $toMarkdown = () =>
  plainAddresses($convertToMarkdownString(TRANSFORMERS));
const $fromMarkdown = (markdown: string) =>
  $convertFromMarkdownString(indentLists(markdown), TRANSFORMERS);
// Only who edits together loads what that takes.
const LiveDraftPlugin = dynamic(
  () =>
    import("@/features/work/components/live-draft-plugin").then(
      (module) => module.LiveDraftPlugin,
    ),
  { ssr: false },
);
const FORMATS = ["bold", "italic", "strikethrough"] as const;
const KEPT_FORMATS: readonly string[] = [...FORMATS, "code"];

export type TaskText = { markdown: string; mention_uuids: string[] };
/** Uuid to name of everybody mentioned; shared in a live draft. */
type People = {
  set: (uuid: string, name: string) => unknown;
  entries: () => IterableIterator<[string, string]>;
};
const listed = (people: People): Mention[] =>
  Array.from(people.entries(), ([uuid, name]) => ({ uuid, name }));

type Attach = (files: File[]) => Promise<WorkTaskAttachment[]>;

function KeysPlugin({ onSubmit }: { onSubmit?: () => void }) {
  const [editor] = useLexicalComposerContext();
  useEffect(
    () =>
      mergeRegister(
        editor.registerCommand(
          KEY_ENTER_COMMAND,
          (event) => {
            if (!onSubmit || !(event?.ctrlKey || event?.metaKey)) return false;
            event.preventDefault();
            onSubmit();
            return true;
          },
          COMMAND_PRIORITY_HIGH,
        ),
        // Ctrl+U would be lost on saving.
        editor.registerCommand(
          FORMAT_TEXT_COMMAND,
          (format) => !KEPT_FORMATS.includes(format),
          COMMAND_PRIORITY_HIGH,
        ),
      ),
    [editor, onSubmit],
  );
  return null;
}

/** Uploads files to the task and links them at the caret. */
function AttachPlugin({ onAttach }: { onAttach: Attach }) {
  const { t } = useLocale();
  const [editor] = useLexicalComposerContext();
  const input = useRef<HTMLInputElement>(null);
  const [pending, setPending] = useState(false);
  const attach = useCallback(
    async (files: File[]) => {
      setPending(true);
      try {
        const added = await onAttach(files);
        editor.update(() => {
          const selection = $getSelection();
          const at = $isRangeSelection(selection)
            ? selection
            : $getRoot().selectEnd();
          at.insertNodes(
            added.flatMap((file) => [
              $createLinkNode(fileHref(file.uuid)).append(
                $createTextNode(file.filename),
              ),
              $createTextNode(" "),
            ]),
          );
        });
      } catch {
        // The upload has told why.
      } finally {
        setPending(false);
      }
    },
    [editor, onAttach],
  );
  useEffect(
    () =>
      editor.registerCommand(
        DRAG_DROP_PASTE,
        (files) => {
          void attach(files);
          return true;
        },
        COMMAND_PRIORITY_HIGH,
      ),
    [attach, editor],
  );
  return (
    <>
      <input
        ref={input}
        type="file"
        multiple
        hidden
        onChange={(event) => {
          const files = Array.from(event.target.files ?? []);
          event.target.value = "";
          if (files.length) void attach(files);
        }}
      />
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={pending}
        aria-label={t("work.tasks.actions.attach")}
        title={t("work.tasks.actions.attach")}
        onClick={() => input.current?.click()}
      >
        <Paperclip className="size-4" />
        {pending ? t("work.tasks.uploading") : null}
      </Button>
    </>
  );
}

/**
 * Marks mentions and codes while they are written. The names are looked up each
 * time: registering again for a new name would mark the whole text at once,
 * and in a live draft each open page would add a mark of its own.
 */
function MarksPlugin({
  people,
  project,
}: {
  people: People;
  project?: string;
}) {
  const match = useCallback(
    (text: string) =>
      markedAt(
        listed(people).map((person) => person.name),
        project,
      )(text),
    [people, project],
  );
  const create = useCallback(
    (text: TextNode) =>
      $createMentionNode(text.getTextContent())
        .setMode("normal")
        .setFormat(text.getFormat()),
    [],
  );
  useLexicalTextEntity(match, MentionNode, create);
  return null;
}

function ChangePlugin({
  initial,
  people,
  live,
  onChange,
}: {
  initial: string;
  people: People;
  live?: LiveDraft;
  onChange: (text: TaskText) => void;
}) {
  const [editor] = useLexicalComposerContext();
  const [first] = useState(() => editor.read(() => $toMarkdown()));
  const report = useCallback(
    (state: EditorState) =>
      state.read(() => {
        const markdown = $toMarkdown();
        const shared = live?.snapshot();
        const written = shared ? shared.written : first;
        onChange({
          // Opening a text must not rewrite it.
          markdown: markdown === written ? (shared?.base ?? initial) : markdown,
          mention_uuids: mentionedIn(
            $getRoot().getTextContent(),
            listed(people),
          ),
        });
      }),
    [first, initial, live, onChange, people],
  );
  // OnChangePlugin says nothing when an empty editor is filled, which is how
  // a kept draft arrives. What counts as unchanged moves when somebody saves.
  useEffect(() => {
    if (!live) return;
    let { base, written } = live.snapshot();
    return mergeRegister(
      editor.registerUpdateListener(
        ({ editorState, dirtyElements, dirtyLeaves }) => {
          if (dirtyElements.size || dirtyLeaves.size) report(editorState);
        },
      ),
      live.subscribe(() => {
        const now = live.snapshot();
        if (now.base === base && now.written === written) return;
        ({ base, written } = now);
        report(editor.getEditorState());
      }),
    );
  }, [editor, live, report]);
  if (live) return null;
  return (
    <OnChangePlugin
      ignoreSelectionChange
      ignoreHistoryMergeTagChange={false}
      onChange={report}
    />
  );
}

/**
 * Editor of descriptions, comments (TMS-36) and wiki pages (TMS-38). Reads and gives Markdown;
 * `initial` and `mentions` count when it opens, so a new `key` empties it.
 * With `live` the text is a draft several people write together (TMS-37).
 */
export function TaskEditor({
  scope,
  projectKey,
  initial = "",
  mentions = [],
  label,
  placeholder = "",
  autoFocus = false,
  className,
  live,
  searchPeople,
  searchTasks,
  onChange,
  onAttach,
  onSubmit,
}: {
  /** Uuid of the task, page or project the text is about. */
  scope: string;
  /** Codes of its tasks are marked. */
  projectKey?: string;
  initial?: string;
  mentions?: Mention[];
  label: string;
  placeholder?: string;
  autoFocus?: boolean;
  /** Of the text area. */
  className?: string;
  live?: { draft: LiveDraft; saved: SavedText; discards: number };
  /** Without it nobody can be mentioned. */
  searchPeople?: (query: string) => Promise<ReferenceItem[]>;
  /** Labels start with the code. */
  searchTasks?: (query: string) => Promise<ReferenceItem[]>;
  onChange: (text: TaskText) => void;
  onAttach?: Attach;
  /** Ctrl+Enter. */
  onSubmit?: () => void;
}) {
  const [box, setBox] = useState<HTMLDivElement | null>(null);
  const [anchor, setAnchor] = useState<HTMLDivElement | null>(null);
  const [isLinkEditMode, setIsLinkEditMode] = useState(false);
  const [own] = useState(
    () => new Map(mentions.map((person) => [person.uuid, person.name])),
  );
  const people: People = live?.draft.people ?? own;
  const sources: ReferenceSource[] = [];
  if (searchPeople) {
    sources.push({
      trigger: "@",
      search: searchPeople,
      text: (person) => `@${person.label}`,
      onPick: (person) => people.set(person.value, person.label),
    });
  }
  if (searchTasks) {
    sources.push({
      trigger: "#",
      search: searchTasks,
      text: (task) => task.label.split(" ")[0] ?? "",
    });
  }
  const extension = useMemo(
    () =>
      defineExtension({
        name: "@clickfix/task-editor",
        namespace: "TaskEditor",
        // What is written before the draft is there would be lost.
        editable: !live,
        dependencies: [
          RichTextExtension,
          // A live draft has its own history, of what this person wrote.
          ...(live ? [] : [HistoryExtension]),
          configExtension(AutoFocusExtension, { disabled: !autoFocus }),
          configExtension(LinkExtension, {
            validateUrl,
            attributes: { rel: "noopener noreferrer", target: "_blank" },
          }),
          AutoLinkExtension,
          configExtension(MarkdownShortcutsExtension, {
            transformers: TRANSFORMERS,
          }),
          configExtension(ListExtension, { shouldPreserveNumbering: false }),
          CheckListExtension,
          HorizontalRuleExtension,
        ],
        nodes: [
          MentionNode,
          CodeNode,
          CodeHighlightNode,
          TableNode,
          TableCellNode,
          TableRowNode,
        ],
        $initialEditorState: live ? null : () => $fromMarkdown(initial),
        // Links look as they will once saved.
        theme: { ...editorTheme, link: TASK_LINK },
      }),
    // The text belongs to the editor from here on.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [],
  );

  return (
    <div
      ref={setBox}
      className="bg-background relative w-full min-w-0 rounded-md border shadow-xs"
    >
      <LexicalExtensionComposer extension={extension} contentEditable={null}>
        <TooltipProvider>
          <ToolbarPlugin>
            {() => (
              <div className="flex min-w-0 flex-wrap items-center gap-2 border-b p-1">
                <BlockFormatDropDown>
                  <FormatParagraph />
                  <FormatHeading levels={["h1", "h2", "h3"]} />
                  <FormatNumberedList />
                  <FormatBulletedList />
                  <FormatCheckList />
                  <FormatCodeBlock />
                  <FormatQuote />
                </BlockFormatDropDown>
                <FontFormatToolbarPlugin formats={FORMATS} />
                <LinkToolbarPlugin setIsLinkEditMode={setIsLinkEditMode} />
                {onAttach ? <AttachPlugin onAttach={onAttach} /> : null}
              </div>
            )}
          </ToolbarPlugin>
          <div ref={setAnchor} className="relative">
            <ContentEditable
              ariaLabel={label}
              placeholder={placeholder}
              className={cn("max-h-[60vh] text-sm", className)}
            />
            <FloatingLinkEditorPlugin
              anchorElem={anchor}
              isLinkEditMode={isLinkEditMode}
              setIsLinkEditMode={setIsLinkEditMode}
            />
          </div>
          <ReferenceMenuPlugin
            scope={scope}
            sources={sources}
            container={box}
          />
          <CodeHighlightPlugin />
          <TablePlugin />
          <MarksPlugin people={people} project={projectKey} />
          <KeysPlugin onSubmit={onSubmit} />
          <ChangePlugin
            initial={initial}
            people={people}
            live={live?.draft}
            onChange={onChange}
          />
          {live ? (
            <LiveDraftPlugin
              {...live}
              mentions={mentions}
              container={anchor}
              $write={$fromMarkdown}
              $read={$toMarkdown}
            />
          ) : null}
        </TooltipProvider>
      </LexicalExtensionComposer>
    </div>
  );
}
