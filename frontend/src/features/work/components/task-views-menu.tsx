"use client";

import { Bookmark, BookmarkPlus, Check, Save, Trash2 } from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Command,
  CommandGroup,
  CommandItem,
  CommandList,
  CommandSeparator,
} from "@/components/ui/command";
import { Input } from "@/components/ui/input";
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@/components/ui/popover";
import {
  useTaskViewMutations,
  useTaskViews,
} from "@/features/work/hooks/use-task-list";
import type { WorkTaskView, WorkTaskViewFilters } from "@/features/work/types";
import { cn } from "@/lib/utils";
import { useDialogs } from "@/providers/dialog-provider";
import { useLocale } from "@/providers/locale-provider";

/** Saved views of the task list, as in the inbox (CF-47). */
export function TaskViewsMenu({
  project,
  canShare,
  activeUuid,
  isChanged,
  current,
  onOpen,
}: {
  project: string;
  canShare: boolean;
  activeUuid: string | null;
  /** The list no longer shows what the open view has saved. */
  isChanged: (view: WorkTaskView) => boolean;
  current: () => WorkTaskViewFilters;
  /** Null leaves the open view. */
  onOpen: (view: WorkTaskView | null) => void;
}) {
  const { t } = useLocale();
  const { confirmDelete } = useDialogs();
  const query = useTaskViews(project);
  const views = query.data ?? [];
  const { create, update, remove } = useTaskViewMutations(project);
  const [open, setOpen] = useState(false);
  const [naming, setNaming] = useState(false);
  const [name, setName] = useState("");
  const [shared, setShared] = useState(false);
  const active = views.find((view) => view.uuid === activeUuid);
  const changed = active ? isChanged(active) : false;

  const close = () => {
    setOpen(false);
    setNaming(false);
    setName("");
    setShared(false);
  };
  const askRemove = async (view: WorkTaskView) => {
    close();
    const ok = await confirmDelete({
      title: t("work.tasks.views.delete_title", { name: view.name }),
      description: t(
        view.shared
          ? "work.tasks.views.delete_shared"
          : "work.tasks.views.delete_personal",
      ),
    });
    if (!ok) return;
    remove.mutate(view.uuid, {
      onSuccess: () => {
        if (view.uuid === activeUuid) onOpen(null);
      },
    });
  };

  return (
    <Popover
      open={open}
      onOpenChange={(next) => (next ? setOpen(true) : close())}
    >
      <PopoverTrigger asChild>
        <Button type="button" size="sm" variant="outline" className="h-9">
          <Bookmark className="size-3.5" />
          <span className="max-w-40 truncate">
            {active?.name ?? t("work.tasks.views.title")}
          </span>
          {changed ? (
            <span className="text-muted-foreground font-normal">
              {t("work.tasks.views.changed")}
            </span>
          ) : null}
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-72 p-0" align="start">
        {naming ? (
          <form
            className="flex flex-col gap-3 p-3"
            onSubmit={(event) => {
              event.preventDefault();
              create.mutate(
                { name: name.trim(), shared, filters: current() },
                {
                  onSuccess: (view) => {
                    close();
                    onOpen(view);
                  },
                },
              );
            }}
          >
            <Input
              autoFocus
              value={name}
              maxLength={60}
              aria-label={t("work.tasks.views.name")}
              placeholder={t("work.tasks.views.name")}
              onChange={(event) => setName(event.target.value)}
            />
            {canShare ? (
              <label className="flex items-center gap-2 text-sm">
                <Checkbox
                  checked={shared}
                  onCheckedChange={(value) => setShared(value === true)}
                />
                {t("work.tasks.views.share")}
              </label>
            ) : null}
            <Button
              type="submit"
              size="sm"
              disabled={!name.trim() || create.isPending}
            >
              {t("work.tasks.actions.save")}
            </Button>
          </form>
        ) : (
          <Command>
            <CommandList>
              {query.isError ? (
                <p className="text-muted-foreground p-3 text-sm">
                  {t("work.tasks.views.load_failed")}
                </p>
              ) : null}
              {views.length ? (
                <CommandGroup heading={t("work.tasks.views.title")}>
                  {views.map((view) => (
                    <CommandItem
                      key={view.uuid}
                      value={view.uuid}
                      onSelect={() => {
                        close();
                        // The open view again: back to what it has saved.
                        onOpen(
                          view.uuid === activeUuid && !changed ? null : view,
                        );
                      }}
                    >
                      <Check
                        className={cn(
                          "size-3.5",
                          view.uuid !== activeUuid && "opacity-0",
                        )}
                      />
                      <span className="truncate">{view.name}</span>
                      {view.shared ? (
                        <span className="text-muted-foreground text-xs">
                          {t("work.tasks.views.shared")}
                        </span>
                      ) : null}
                      {view.can_edit ? (
                        <button
                          type="button"
                          aria-label={t("work.tasks.views.delete", {
                            name: view.name,
                          })}
                          className="text-muted-foreground hover:text-destructive focus-visible:ring-ring/50 ms-auto rounded-sm outline-none focus-visible:ring-2"
                          onClick={(event) => {
                            event.stopPropagation();
                            void askRemove(view);
                          }}
                        >
                          <Trash2 className="size-3.5" aria-hidden />
                        </button>
                      ) : null}
                    </CommandItem>
                  ))}
                </CommandGroup>
              ) : null}
              {views.length ? <CommandSeparator /> : null}
              <CommandGroup>
                {active?.can_edit && changed ? (
                  <CommandItem
                    value="update"
                    disabled={update.isPending}
                    onSelect={() => {
                      update.mutate({
                        uuid: active.uuid,
                        filters: current(),
                      });
                      close();
                    }}
                  >
                    <Save className="size-3.5" />
                    <span className="truncate">
                      {t("work.tasks.views.update", { name: active.name })}
                    </span>
                  </CommandItem>
                ) : null}
                <CommandItem value="new" onSelect={() => setNaming(true)}>
                  <BookmarkPlus className="size-3.5" />
                  {t("work.tasks.views.save_current")}
                </CommandItem>
              </CommandGroup>
            </CommandList>
          </Command>
        )}
      </PopoverContent>
    </Popover>
  );
}
