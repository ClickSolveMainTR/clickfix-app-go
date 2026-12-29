/** Somebody a text mentions, by the name it shows. */
export type Mention = { uuid: string; name: string };

export const toMention = (person: {
  uuid: string;
  name: string;
  surname: string;
}): Mention => ({
  uuid: person.uuid,
  name: `${person.name} ${person.surname}`.trim(),
});

export type TaskLink = { uuid: string; code: string; title: string };

const CODE =
  /(?<![\p{L}\p{N}_/-])[A-Z][A-Z0-9]{1,9}-[1-9]\d{0,8}(?![\p{L}\p{N}_-])/gu;
/** What `GET /v1/work/task-refs` takes at once. */
const MAX_CODES = 50;
const FILE = "#file-";

/** Codes like MOB-12 in a text. Not each is a task: UTF-8 looks the same. */
export function taskCodes(text: string): string[] {
  return [...new Set(text.match(CODE) ?? [])].slice(0, MAX_CODES);
}

/** Files of the task are linked by id: their addresses live for minutes. */
export const fileHref = (uuid: string) => `${FILE}${uuid}`;
export const fileOfHref = (href: string | undefined) =>
  href?.startsWith(FILE) ? href.slice(FILE.length) : null;

const escape = (text: string) => text.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** Finds `@name` as a whole, also before a suffix: "@Elif Y'ye". */
function mentionPattern(names: string[]): string | null {
  const known = [...new Set(names.filter(Boolean))]
    // "Ali Tan" before "Ali T".
    .sort((a, b) => b.length - a.length)
    .map(escape);
  return known.length
    ? `(?<![\\p{L}\\p{N}_@])@(?:${known.join("|")})(?![\\p{L}\\p{N}_])`
    : null;
}

/** The people the text still mentions, for `mention_uuids`. */
export function mentionedIn(text: string, people: Mention[]): string[] {
  const pattern = mentionPattern(people.map((person) => person.name));
  if (!pattern) return [];
  const found = new Set(text.match(new RegExp(pattern, "gu")) ?? []);
  return [
    ...new Set(
      people
        .filter((person) => found.has(`@${person.name}`))
        .map((person) => person.uuid),
    ),
  ];
}

/** Where the editor marks a mention or a task of the project, first one only. */
export function markedAt(names: string[], projectKey?: string) {
  const code =
    projectKey &&
    `(?<![\\p{L}\\p{N}_/-])${escape(projectKey)}-[1-9]\\d{0,8}(?![\\p{L}\\p{N}_-])`;
  const source = [mentionPattern(names), code].filter(Boolean).join("|");
  if (!source) return () => null;
  const pattern = new RegExp(source, "u");
  return (text: string) => {
    const match = pattern.exec(text);
    return match
      ? { start: match.index, end: match.index + match[0].length }
      : null;
  };
}

const FENCE = /^\s*(?:```|~~~)/;
const LIST_ITEM = /^(\s*)((?:[-*+]|\d{1,9}[.)])\s.*)$/;

/**
 * Indents nested lists by four spaces a level, the only way the editor reads
 * them; texts written by hand mostly use two.
 */
export function indentLists(markdown: string): string {
  let fenced = false;
  let levels: number[] = [];
  return markdown
    .split("\n")
    .map((line) => {
      if (FENCE.test(line)) fenced = !fenced;
      const item = fenced ? null : LIST_ITEM.exec(line);
      if (!item) {
        if (line.trim() && !/^\s/.test(line)) levels = [];
        return line;
      }
      const indent = item[1]!.replace(/\t/g, "    ").length;
      // Four spaces without a list above are code.
      if (!levels.length && indent > 3) return line;
      levels = levels.filter((level) => level < indent);
      levels.push(indent);
      return "    ".repeat(levels.length - 1) + item[2];
    })
    .join("\n");
}

/**
 * Takes the escapes of the editor out of plain addresses: in `a\\_b` the
 * backslash would become part of the link.
 */
export function plainAddresses(markdown: string): string {
  let fenced = false;
  return markdown
    .split("\n")
    .map((line) => {
      if (FENCE.test(line)) fenced = !fenced;
      return fenced
        ? line
        : line.replace(/(?:https?:\/\/|www\.)[^\s<>]+/g, (address) =>
            address.replaceAll("\\_", "_"),
          );
    })
    .join("\n");
}

type Node = {
  type: string;
  value?: string;
  url?: string;
  title?: string | null;
  children?: Node[];
};

export const MENTION_HREF = "#mention";

/**
 * Remark plugin: turns codes of known tasks and mentions into links, and keeps
 * the line breaks of the writer. Text in code and in links stays as it is.
 */
export function remarkTaskText({
  tasks,
  names,
  taskHref,
}: {
  tasks: TaskLink[];
  names: string[];
  taskHref: (uuid: string) => string;
}) {
  const byCode = new Map(tasks.map((task) => [task.code, task]));
  const pattern = new RegExp(
    [mentionPattern(names), CODE.source].filter(Boolean).join("|"),
    "gu",
  );
  const lines = (text: string): Node[] =>
    text
      .split("\n")
      .flatMap((value, index) => [
        ...(index ? [{ type: "break" }] : []),
        ...(value ? [{ type: "text", value }] : []),
      ]);
  const split = (text: string): Node[] => {
    const out: Node[] = [];
    let at = 0;
    for (const match of text.matchAll(pattern)) {
      const token = match[0];
      const task = byCode.get(token);
      if (!task && !token.startsWith("@")) continue;
      if (match.index > at) {
        out.push(...lines(text.slice(at, match.index)));
      }
      out.push({
        type: "link",
        url: task ? taskHref(task.uuid) : MENTION_HREF,
        title: task?.title ?? null,
        children: [{ type: "text", value: token }],
      });
      at = match.index + token.length;
    }
    return [...out, ...lines(text.slice(at))];
  };
  const walk = (node: Node) => {
    if (!node.children || node.type === "link" || node.type === "linkReference")
      return;
    node.children = node.children.flatMap((child) => {
      if (child.type === "text") return split(child.value ?? "");
      walk(child);
      return [child];
    });
  };
  return () => walk;
}
