"use client";

import {
  FilePlus2,
  FolderInput,
  History,
  MoreHorizontal,
  Pencil,
  Trash2,
} from "lucide-react";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { TaskMarkdown } from "@/features/work/components/task-markdown";
import {
  WikiHistoryDialog,
  WikiMoveDialog,
} from "@/features/work/components/wiki-dialogs";
import { WikiPageForm } from "@/features/work/components/wiki-page-form";
import { usePage, usePageMutation } from "@/features/work/hooks/use-pages";
import { pagesService } from "@/features/work/services/pages.service";
import type { WorkPageNode } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { datetime } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** One page to read; the pencil turns it into a form. */
export function WikiPageView({
  uuid,
  items,
  editing,
  onEditing,
  onUnsaved,
  onAddBelow,
  onDeleted,
}: {
  uuid: string;
  /** The other pages of the space. */
  items: WorkPageNode[];
  editing: boolean;
  onEditing: (editing: boolean) => void;
  onUnsaved: (unsaved: boolean) => void;
  onAddBelow: () => void;
  onDeleted: () => void;
}) {
  const { t, locale } = useLocale();
  const query = usePage(uuid);
  const [open, setOpen] = useState<"history" | "move" | "delete" | null>(null);
  const remove = usePageMutation((slug, _: void) =>
    pagesService.remove(slug, uuid),
  );
  const gone =
    isApiError(query.error) &&
    (query.error.isNotFound || query.error.isForbidden);
  const page = gone ? undefined : query.data;
  if (query.isError && !page) {
    return (
      <ErrorState
        title={t(gone ? "work.wiki.not_found" : "work.wiki.load_failed")}
        onRetry={() => void query.refetch()}
      />
    );
  }
  if (!page) return <Loading label={t("common.loading")} />;
  if (editing && page.can_edit) {
    return (
      <WikiPageForm
        page={page}
        onUnsaved={onUnsaved}
        onClose={() => onEditing(false)}
      />
    );
  }
  const time = datetime(page.updated_at, undefined, locale);
  return (
    <EntitySectionCard
      title={page.title}
      description={
        page.updated_by && page.scope !== "personal"
          ? t("work.wiki.updated_by", {
              name: `${page.updated_by.name} ${page.updated_by.surname}`.trim(),
              time,
            })
          : t("work.wiki.updated_at", { time })
      }
      actions={
        <div className="flex flex-wrap gap-2">
          {page.can_edit ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => onEditing(true)}
            >
              <Pencil className="size-4" />
              {t("work.wiki.actions.edit")}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setOpen("history")}
          >
            <History className="size-4" />
            {t("work.wiki.actions.history")}
          </Button>
          {page.can_edit ? (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  aria-label={t("work.wiki.actions.more")}
                >
                  <MoreHorizontal className="size-4" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onSelect={onAddBelow}>
                  <FilePlus2 className="size-4" />
                  {t("work.wiki.actions.add_below")}
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={() => setOpen("move")}>
                  <FolderInput className="size-4" />
                  {t("work.wiki.actions.move")}
                </DropdownMenuItem>
                <DropdownMenuItem
                  variant="destructive"
                  onSelect={() => setOpen("delete")}
                >
                  <Trash2 className="size-4" />
                  {t("work.wiki.actions.delete")}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          ) : null}
        </div>
      }
    >
      {page.body.trim() ? (
        <TaskMarkdown markdown={page.body} />
      ) : (
        <p className="text-muted-foreground text-sm">
          {t("work.wiki.no_text")}
        </p>
      )}
      {open === "history" ? (
        <WikiHistoryDialog page={page} onClose={() => setOpen(null)} />
      ) : null}
      {open === "move" ? (
        <WikiMoveDialog
          page={page}
          items={items}
          onClose={() => setOpen(null)}
        />
      ) : null}
      <ConfirmDialog
        open={open === "delete"}
        title={t("work.wiki.delete_title", { title: page.title })}
        description={t("work.wiki.delete_text")}
        confirmLabel={t("work.wiki.actions.delete")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setOpen(null)}
        onConfirm={() =>
          remove.mutate(undefined, {
            onSuccess: () => {
              appToast.success(t("work.wiki.toast.deleted"));
              onDeleted();
            },
          })
        }
      />
    </EntitySectionCard>
  );
}
