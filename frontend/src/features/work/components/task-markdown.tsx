"use client";

import { Paperclip } from "lucide-react";
import Link from "next/link";
import { useMemo } from "react";

import { MarkdownContent } from "@/components/markdown/markdown-content";
import { routes } from "@/config/routes";
import { useTaskMutation, useTaskRefs } from "@/features/work/hooks/use-tasks";
import {
  fileOfHref,
  MENTION_HREF,
  remarkTaskText,
  taskCodes,
  toMention,
} from "@/features/work/lib/task-text";
import { tasksService } from "@/features/work/services/tasks.service";
import type { WorkTaskPerson } from "@/features/work/types";

const NOBODY: WorkTaskPerson[] = [];

export const TASK_LINK =
  "text-signal-text font-medium underline underline-offset-4 hover:no-underline";

/**
 * A description, a comment (TMS-36) or a wiki page (TMS-38): codes of tasks the reader sees are
 * links, mentions stand out and files of the task open.
 */
export function TaskMarkdown({
  task,
  markdown,
  mentions = NOBODY,
}: {
  /** Whose files the text links to. */
  task?: string;
  markdown: string;
  mentions?: WorkTaskPerson[];
}) {
  const codes = useMemo(() => taskCodes(markdown), [markdown]);
  const refs = useTaskRefs(codes);
  const { mutate: openFile } = useTaskMutation((slug, uuid: string) =>
    tasksService.openAttachment(slug, task ?? "", uuid),
  );
  const plugins = useMemo(
    () => [
      remarkTaskText({
        tasks: refs.data ?? [],
        names: mentions.map((person) => toMention(person).name),
        taskHref: routes.cms.workTask,
      }),
    ],
    [mentions, refs.data],
  );
  return (
    <MarkdownContent
      markdown={markdown}
      remarkPlugins={plugins}
      componentsOverride={{
        a: ({ node: _node, href, title, children }) => {
          const file = fileOfHref(href);
          if (file && task) {
            return (
              <button
                type="button"
                className={`${TASK_LINK} inline-flex max-w-full items-center gap-1 align-bottom`}
                onClick={() => openFile(file)}
              >
                <Paperclip className="size-3.5 shrink-0" />
                <span className="truncate">{children}</span>
              </button>
            );
          }
          if (href === MENTION_HREF) {
            return (
              <span className="text-primary bg-primary/10 rounded-sm px-1">
                {children}
              </span>
            );
          }
          if (href?.startsWith("/")) {
            return (
              <Link href={href} title={title} className={TASK_LINK}>
                {children}
              </Link>
            );
          }
          return (
            <a
              href={href}
              title={title}
              className={TASK_LINK}
              target="_blank"
              rel="noopener noreferrer nofollow"
            >
              {children}
            </a>
          );
        },
      }}
    />
  );
}
