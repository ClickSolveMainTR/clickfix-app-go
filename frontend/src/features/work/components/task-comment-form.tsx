"use client";

import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";

import { Button } from "@/components/ui/button";
import { Textarea } from "@/components/ui/textarea";
import {
  insertMention,
  mentionQueryAt,
  serializeMentions,
  type Mention,
} from "@/features/team-chat/lib/mentions";
import { useTaskPeople } from "@/features/work/hooks/use-tasks";
import type {
  WorkComment,
  WorkCommentInput,
  WorkTaskDetail,
} from "@/features/work/types";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

/** Writes a comment, or changes `comment`. `@` offers people to mention. */
export function TaskCommentForm({
  task,
  comment,
  isPending,
  onSubmit,
  onCancel,
}: {
  task: WorkTaskDetail;
  comment?: WorkComment;
  isPending: boolean;
  /** `done` empties the form. */
  onSubmit: (body: WorkCommentInput, done: () => void) => void;
  onCancel?: () => void;
}) {
  const { t } = useLocale();
  const loadPeople = useTaskPeople(task);
  const area = useRef<HTMLTextAreaElement>(null);
  const caret = useRef<number | null>(null);
  const [text, setText] = useState(comment?.body ?? "");
  const [mentions, setMentions] = useState<Mention[]>(
    () =>
      comment?.mentions.map((person) => ({
        uuid: person.uuid,
        name: `${person.name} ${person.surname}`.trim(),
      })) ?? [],
  );
  const [search, setSearch] = useState<string | null>(null);
  const [index, setIndex] = useState(0);
  const people = useQuery({
    queryKey: ["work", "mention-people", task.uuid, search],
    queryFn: () => loadPeople(search ?? ""),
    enabled: search !== null,
    staleTime: 30_000,
  });
  const offered = search === null ? [] : (people.data ?? []).slice(0, 6);

  useEffect(() => {
    if (caret.current === null) return;
    area.current?.focus();
    area.current?.setSelectionRange(caret.current, caret.current);
    caret.current = null;
  }, [text]);

  const pick = (person: { value: string; label: string }) => {
    if (!area.current) return;
    const next = insertMention(text, area.current.selectionStart, person.label);
    caret.current = next.caret;
    setText(next.text);
    setMentions((now) => [
      ...now.filter((mention) => mention.uuid !== person.value),
      { uuid: person.value, name: person.label },
    ]);
    setSearch(null);
  };
  const submit = () => {
    const body = text.trim();
    if (!body || isPending) return;
    onSubmit({ body, mention_uuids: serializeMentions(body, mentions) }, () => {
      setText("");
      setMentions([]);
      setSearch(null);
    });
  };
  const onKeyDown = (event: React.KeyboardEvent) => {
    if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) {
      event.preventDefault();
      submit();
      return;
    }
    if (!offered.length) return;
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      const step = event.key === "ArrowDown" ? 1 : -1;
      setIndex((now) => (now + step + offered.length) % offered.length);
    } else if (event.key === "Enter" || event.key === "Tab") {
      const person = offered[index];
      if (!person) return;
      event.preventDefault();
      pick(person);
    } else if (event.key === "Escape") {
      event.preventDefault();
      setSearch(null);
    }
  };

  return (
    <form
      className="space-y-2"
      onSubmit={(event) => {
        event.preventDefault();
        submit();
      }}
    >
      <div className="relative">
        <Textarea
          ref={area}
          value={text}
          rows={3}
          maxLength={10000}
          autoFocus={Boolean(comment)}
          placeholder={t("work.tasks.comment_placeholder")}
          aria-label={t("work.tasks.comment_placeholder")}
          onChange={(event) => {
            setText(event.target.value);
            setSearch(
              mentionQueryAt(event.target.value, event.target.selectionStart),
            );
            setIndex(0);
          }}
          onKeyDown={onKeyDown}
          onBlur={() => setSearch(null)}
        />
        {offered.length ? (
          <ul className="bg-popover absolute inset-x-0 top-full z-20 mt-1 rounded-md border p-1 shadow-md">
            {offered.map((person, at) => (
              <li key={person.value}>
                <button
                  type="button"
                  className={cn(
                    "w-full rounded-sm px-2 py-1.5 text-start text-sm",
                    at === index && "bg-accent",
                  )}
                  // Keeps the caret in the text.
                  onMouseDown={(event) => event.preventDefault()}
                  onClick={() => pick(person)}
                >
                  {person.label}{" "}
                  <span className="text-muted-foreground text-xs">
                    {person.description}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        ) : null}
      </div>
      <div className="flex justify-end gap-2">
        {onCancel ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={isPending}
            onClick={onCancel}
          >
            {t("form.cancel")}
          </Button>
        ) : null}
        <Button type="submit" size="sm" disabled={isPending || !text.trim()}>
          {t(
            comment ? "work.tasks.actions.save" : "work.tasks.actions.comment",
          )}
        </Button>
      </div>
    </form>
  );
}
