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
  FORMAT_TEXT_COMMAND,
  KEY_ENTER_COMMAND,
  mergeRegister,
  type TextNode,
} from "lexical";
import { Paperclip } from "lucide-react";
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
const FORMATS = ["bold", "italic", "strikethrough"] as const;
const KEPT_FORMATS: readonly string[] = [...FORMATS, "code"];

export type TaskText = { markdown: string; mention_uuids: string[] };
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

/** Marks mentions and codes while they are written. */
function MarksPlugin({ names, project }: { names: string; project: string }) {
  const match = useMemo(
    () => markedAt(names.split("\n"), project),
    [names, project],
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
  onChange,
}: {
  initial: string;
  people: Mention[];
  onChange: (text: TaskText) => void;
}) {
  const [editor] = useLexicalComposerContext();
  const [first] = useState(() => editor.read(() => $toMarkdown()));
  return (
    <OnChangePlugin
      ignoreSelectionChange
      // A pick is known one update later, when the name gets its mark.
      ignoreHistoryMergeTagChange={false}
      onChange={(state) =>
        state.read(() => {
          const markdown = $toMarkdown();
          onChange({
            // Opening a text must not rewrite it.
            markdown: markdown === first ? initial : markdown,
            mention_uuids: mentionedIn($getRoot().getTextContent(), people),
          });
        })
      }
    />
  );
}

/**
 * Editor of descriptions and comments (TMS-36). Reads and gives Markdown;
 * `initial` and `mentions` count when it opens, so a new `key` empties it.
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
  searchPeople,
  searchTasks,
  onChange,
  onAttach,
  onSubmit,
}: {
  /** Uuid of the task or project the text is about. */
  scope: string;
  projectKey: string;
  initial?: string;
  mentions?: Mention[];
  label: string;
  placeholder?: string;
  autoFocus?: boolean;
  /** Of the text area. */
  className?: string;
  searchPeople: (query: string) => Promise<ReferenceItem[]>;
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
  const [people, setPeople] = useState<Mention[]>(mentions);
  const sources: ReferenceSource[] = [
    {
      trigger: "@",
      search: searchPeople,
      text: (person) => `@${person.label}`,
      onPick: (person) =>
        setPeople((now) => [
          ...now.filter((one) => one.uuid !== person.value),
          { uuid: person.value, name: person.label },
        ]),
    },
  ];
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
        dependencies: [
          RichTextExtension,
          HistoryExtension,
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
        $initialEditorState() {
          $convertFromMarkdownString(indentLists(initial), TRANSFORMERS);
        },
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
          <MarksPlugin
            names={people.map((person) => person.name).join("\n")}
            project={projectKey}
          />
          <KeysPlugin onSubmit={onSubmit} />
          <ChangePlugin initial={initial} people={people} onChange={onChange} />
        </TooltipProvider>
      </LexicalExtensionComposer>
    </div>
  );
}
