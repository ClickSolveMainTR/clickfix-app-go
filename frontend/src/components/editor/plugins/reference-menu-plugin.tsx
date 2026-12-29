import { useMemo, useState } from "react";

import { useLexicalComposerContext } from "@lexical/react/LexicalComposerContext";
import {
  LexicalTypeaheadMenuPlugin,
  MenuOption,
} from "@lexical/react/LexicalTypeaheadMenuPlugin";
import { useQuery } from "@tanstack/react-query";
import { $createTextNode, type TextNode } from "lexical";

import { cn } from "@/lib/utils";

export type ReferenceItem = {
  value: string;
  label: string;
  description?: string;
};

export type ReferenceSource = {
  /** One character that opens the menu, such as `@`. */
  trigger: string;
  search: (query: string) => Promise<ReferenceItem[]>;
  /** The text that takes the place of the query. */
  text: (item: ReferenceItem) => string;
  /** Called before the text goes in. */
  onPick?: (item: ReferenceItem) => void;
};

const MAX_OPTIONS = 6;
const WIDTH = 288;

class ReferenceOption extends MenuOption {
  readonly item: ReferenceItem;
  constructor(item: ReferenceItem) {
    super(item.value);
    this.item = item;
  }
}

/**
 * Offers people, tasks and the like while the text before the caret is a
 * trigger with a query. `container` is the positioned element around the
 * editor: the menu stays inside it, so it also works in a dialog.
 */
export function ReferenceMenuPlugin({
  scope,
  sources,
  container,
}: {
  /** Tells the results of one editor from those of another. */
  scope: string;
  sources: ReferenceSource[];
  container: HTMLElement | null;
}) {
  const [editor] = useLexicalComposerContext();
  // With its trigger.
  const [query, setQuery] = useState<string | null>(null);
  const [place, setPlace] = useState({ top: 0, left: 0 });
  const source = sources.find((one) => query?.startsWith(one.trigger));
  const results = useQuery({
    queryKey: ["editor-references", scope, query],
    queryFn: () => source!.search(query!.slice(1)),
    enabled: Boolean(source),
    staleTime: 30_000,
  });
  const options = useMemo(
    () =>
      (results.data ?? [])
        .slice(0, MAX_OPTIONS)
        .map((item) => new ReferenceOption(item)),
    [results.data],
  );

  return (
    <LexicalTypeaheadMenuPlugin<ReferenceOption>
      options={options}
      onQueryChange={setQuery}
      triggerFn={(text) => {
        const match = /(^|\s|\()(\S)([^\s@#]{0,40})$/.exec(text);
        if (!match || !sources.some((one) => one.trigger === match[2])) {
          return null;
        }
        const token = match[2] + match[3];
        return {
          leadOffset: match.index + match[1].length,
          matchingString: token,
          replaceableString: token,
        };
      }}
      onOpen={(resolution) => {
        if (!container) return;
        const caret = resolution.getRect();
        const box = container.getBoundingClientRect();
        setPlace({
          top: caret.bottom - box.top + 4,
          left: Math.max(
            0,
            Math.min(caret.left - box.left, box.width - WIDTH - 8),
          ),
        });
      }}
      onSelectOption={(
        option,
        typed: TextNode | null,
        closeMenu: () => void,
      ) => {
        if (!source) return;
        source.onPick?.(option.item);
        editor.update(() => {
          const text = $createTextNode(`${source.text(option.item)} `);
          if (typed) typed.replace(text);
          text.select();
          closeMenu();
        });
      }}
      menuRenderFn={(
        _anchor,
        { selectedIndex, selectOptionAndCleanUp, setHighlightedIndex },
      ) =>
        options.length ? (
          <ul
            role="listbox"
            style={{ ...place, width: WIDTH }}
            className="bg-popover absolute z-20 max-w-full rounded-md border p-1 shadow-md"
          >
            {options.map((option, index) => (
              <li
                key={option.key}
                role="option"
                aria-selected={index === selectedIndex}
                className={cn(
                  "cursor-pointer truncate rounded-sm px-2 py-1.5 text-sm",
                  index === selectedIndex && "bg-accent",
                )}
                onMouseEnter={() => setHighlightedIndex(index)}
                // Keeps the caret in the text.
                onMouseDown={(event) => event.preventDefault()}
                onClick={() => selectOptionAndCleanUp(option)}
              >
                {option.item.label}{" "}
                <span className="text-muted-foreground text-xs">
                  {option.item.description}
                </span>
              </li>
            ))}
          </ul>
        ) : null
      }
    />
  );
}
