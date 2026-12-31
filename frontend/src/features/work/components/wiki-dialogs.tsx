"use client";

import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { TaskMarkdown } from "@/features/work/components/task-markdown";
import { PagedList } from "@/features/work/components/task-parts";
import {
  usePageMutation,
  usePages,
  usePageVersion,
  usePageVersions,
} from "@/features/work/hooks/use-pages";
import { goalTree } from "@/features/work/lib/goal-tree";
import { pageParents } from "@/features/work/lib/page-tree";
import {
  type PageSpace,
  pagesService,
} from "@/features/work/services/pages.service";
import type { WorkPage, WorkPageNode } from "@/features/work/types";
import { datetime } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const TOP = "top";

function WikiDialog({
  title,
  description,
  wide,
  onClose,
  children,
}: {
  title: string;
  description: string;
  wide?: boolean;
  onClose: () => void;
  children: React.ReactNode;
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        className={`max-h-[85vh] overflow-y-auto ${wide ? "sm:max-w-3xl" : ""}`}
      >
        <DialogHeader>
          <DialogTitle className="break-words">{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        {children}
      </DialogContent>
    </Dialog>
  );
}

/** Names a new page; its text is written afterwards. */
export function WikiCreateDialog({
  space,
  parent,
  onClose,
  onCreated,
}: {
  space: PageSpace;
  parent: WorkPageNode | null;
  onClose: () => void;
  onCreated: (page: WorkPage) => void;
}) {
  const { t } = useLocale();
  const [title, setTitle] = useState("");
  const create = usePageMutation((slug, name: string) =>
    pagesService.create(slug, space, {
      title: name,
      parent_uuid: parent?.uuid,
    }),
  );
  return (
    <WikiDialog
      title={t("work.wiki.actions.add")}
      description={
        parent
          ? t("work.wiki.below_hint", { title: parent.title })
          : t(`work.wiki.add_hint.${space.scope}`)
      }
      onClose={onClose}
    >
      <form
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          // Forms around the page, through the portal.
          event.stopPropagation();
          create.mutate(title.trim(), { onSuccess: onCreated });
        }}
      >
        <div className="space-y-2">
          <Label htmlFor="new-page-title">{t("work.wiki.fields.title")}</Label>
          <Input
            id="new-page-title"
            value={title}
            maxLength={200}
            autoFocus
            onChange={(event) => setTitle(event.target.value)}
          />
        </div>
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button type="submit" disabled={!title.trim() || create.isPending}>
            {t("work.wiki.actions.create")}
          </Button>
        </DialogFooter>
      </form>
    </WikiDialog>
  );
}

/** Puts a page with everything below it under another one. */
export function WikiMoveDialog({
  page,
  items,
  onClose,
}: {
  page: WorkPage;
  items: WorkPageNode[];
  onClose: () => void;
}) {
  const { t } = useLocale();
  const now = page.parent_uuid ?? TOP;
  const [parent, setParent] = useState(now);
  const move = usePageMutation((slug, to: string) =>
    pagesService.update(slug, page.uuid, {
      parent_uuid: to === TOP ? null : to,
    }),
  );
  return (
    <WikiDialog
      title={t("work.wiki.move_title", { title: page.title })}
      description={t("work.wiki.move_hint")}
      onClose={onClose}
    >
      <Select value={parent} onValueChange={setParent}>
        <SelectTrigger
          className="w-full"
          aria-label={t("work.wiki.fields.parent")}
        >
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={TOP}>{t("work.wiki.top_level")}</SelectItem>
          {goalTree(pageParents(items, page.uuid)).map(({ goal, depth }) => (
            <SelectItem key={goal.uuid} value={goal.uuid}>
              <span style={{ paddingLeft: `${depth}rem` }}>{goal.title}</span>
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t("form.cancel")}
        </Button>
        <Button
          type="button"
          disabled={parent === now || move.isPending}
          onClick={() =>
            move.mutate(parent, {
              onSuccess: () => {
                appToast.success(t("work.wiki.toast.moved"));
                onClose();
              },
            })
          }
        >
          {t("work.wiki.actions.move")}
        </Button>
      </DialogFooter>
    </WikiDialog>
  );
}

/** Every saved text of a page; an old one can be read and brought back. */
export function WikiHistoryDialog({
  page,
  onClose,
}: {
  page: WorkPage;
  onClose: () => void;
}) {
  const { t, locale } = useLocale();
  const [picked, setPicked] = useState<number | null>(null);
  const { query, items } = usePageVersions(page.uuid);
  return (
    <WikiDialog
      wide
      title={t("work.wiki.history_title", { title: page.title })}
      description={t("work.wiki.history_hint")}
      onClose={onClose}
    >
      {picked === null ? (
        <PagedList query={query} empty={null}>
          <ol className="divide-y rounded-md border">
            {items.map((one) => (
              <li key={one.version}>
                <button
                  type="button"
                  className="hover:bg-muted/50 w-full space-y-0.5 px-3 py-2 text-left text-sm"
                  onClick={() => setPicked(one.version)}
                >
                  <span className="flex flex-wrap gap-x-2">
                    <span className="font-medium">
                      {t("work.wiki.version", { number: one.version })}
                    </span>
                    {one.version === page.version ? (
                      <span className="text-muted-foreground">
                        {t("work.wiki.current")}
                      </span>
                    ) : null}
                    {one.restored_from ? (
                      <span className="text-muted-foreground">
                        {t("work.wiki.restored_from", {
                          number: one.restored_from,
                        })}
                      </span>
                    ) : null}
                  </span>
                  <span className="text-muted-foreground block text-xs">
                    {datetime(one.created_at, undefined, locale)}
                    {" · "}
                    {one.saved_by
                      ? `${one.saved_by.name} ${one.saved_by.surname}`.trim()
                      : t("work.wiki.somebody")}
                  </span>
                </button>
              </li>
            ))}
          </ol>
        </PagedList>
      ) : (
        <OldVersion
          page={page}
          version={picked}
          onBack={() => setPicked(null)}
          onRestored={onClose}
        />
      )}
    </WikiDialog>
  );
}

function OldVersion({
  page,
  version,
  onBack,
  onRestored,
}: {
  page: WorkPage;
  version: number;
  onBack: () => void;
  onRestored: () => void;
}) {
  const { t } = useLocale();
  const query = usePageVersion(page.uuid, version);
  const restore = usePageMutation((slug, seen: number) =>
    pagesService.restoreVersion(slug, page.uuid, version, seen),
  );
  const old = query.data;
  return (
    <div className="min-w-0 space-y-4">
      {query.isError ? (
        <ErrorState
          title={t("work.wiki.load_failed")}
          onRetry={() => void query.refetch()}
        />
      ) : !old ? (
        <Loading label={t("common.loading")} />
      ) : (
        <div className="space-y-3 rounded-md border p-4">
          <h3 className="font-semibold break-words">{old.title}</h3>
          {old.body.trim() ? (
            <TaskMarkdown markdown={old.body} />
          ) : (
            <p className="text-muted-foreground text-sm">
              {t("work.wiki.no_text")}
            </p>
          )}
        </div>
      )}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onBack}>
          {t("work.wiki.actions.back")}
        </Button>
        {page.can_edit && version !== page.version ? (
          <Button
            type="button"
            disabled={!old || restore.isPending}
            onClick={() =>
              restore.mutate(page.version, {
                onSuccess: () => {
                  appToast.success(
                    t("work.wiki.toast.version_restored", { number: version }),
                  );
                  onRestored();
                },
              })
            }
          >
            {t("work.wiki.actions.restore_version")}
          </Button>
        ) : null}
      </DialogFooter>
    </div>
  );
}

/** Deleted pages, each with the pages that went with it. */
export function WikiTrashDialog({
  space,
  canRestore,
  onClose,
  onRestored,
}: {
  space: PageSpace;
  canRestore: boolean;
  onClose: () => void;
  onRestored: (page: WorkPage) => void;
}) {
  const { t, locale } = useLocale();
  const query = usePages(space, true);
  const restore = usePageMutation((slug, uuid: string) =>
    pagesService.restore(slug, uuid),
  );
  return (
    <WikiDialog
      title={t("work.wiki.trash_title")}
      description={t("work.wiki.trash_hint")}
      onClose={onClose}
    >
      {query.isError ? (
        <ErrorState
          title={t("work.wiki.load_failed")}
          onRetry={() => void query.refetch()}
        />
      ) : !query.data ? (
        <Loading label={t("common.loading")} />
      ) : query.data.items.length === 0 ? (
        <p className="text-muted-foreground text-sm">
          {t("work.wiki.trash_empty")}
        </p>
      ) : (
        <ul className="divide-y rounded-md border">
          {query.data.items.map((one) => (
            <li key={one.uuid} className="flex items-center gap-3 px-3 py-2">
              <div className="min-w-0 flex-1 text-sm">
                <p className="font-medium break-words">{one.title}</p>
                <p className="text-muted-foreground text-xs">
                  {one.deleted_at
                    ? datetime(one.deleted_at, undefined, locale)
                    : null}
                  {one.page_count > 1
                    ? ` · ${t("work.wiki.trash_below", { count: one.page_count - 1 })}`
                    : null}
                </p>
              </div>
              {canRestore ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={restore.isPending}
                  onClick={() =>
                    restore.mutate(one.uuid, {
                      onSuccess: (page) => {
                        appToast.success(t("work.wiki.toast.restored"));
                        onRestored(page);
                      },
                    })
                  }
                >
                  {t("work.wiki.actions.restore")}
                </Button>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </WikiDialog>
  );
}
