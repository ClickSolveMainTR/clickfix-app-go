"use client";

import { FileText, Plus, Trash2 } from "lucide-react";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { Button } from "@/components/ui/button";
import {
  WikiCreateDialog,
  WikiTrashDialog,
} from "@/features/work/components/wiki-dialogs";
import { WikiPageView } from "@/features/work/components/wiki-page-view";
import { usePages } from "@/features/work/hooks/use-pages";
import { goalTree } from "@/features/work/lib/goal-tree";
import type { PageSpace } from "@/features/work/services/pages.service";
import type { WorkPageNode } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

/**
 * The page tree of one space and the page that is open (`?page=`, TMS-38).
 * Used for notes, a department wiki and a project wiki.
 */
export function WikiSpace({ space }: { space: PageSpace }) {
  const { t } = useLocale();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const query = usePages(space);
  const [editing, setEditing] = useState("");
  const [unsaved, setUnsaved] = useState(false);
  const [next, setNext] = useState<string | null>(null);
  // Below which page the new one goes; null is the top.
  const [adding, setAdding] = useState<{ below: WorkPageNode | null } | null>(
    null,
  );
  const [trash, setTrash] = useState(false);

  const denied =
    isApiError(query.error) &&
    (query.error.isNotFound || query.error.isForbidden);
  const list = denied ? undefined : query.data;
  if (query.isError && !list) {
    return (
      <ErrorState
        title={t(
          denied ? "work.wiki.space_not_found" : "work.wiki.load_failed",
        )}
        onRetry={() => void query.refetch()}
      />
    );
  }
  if (!list) return <Loading label={t("common.loading")} />;

  const rows = goalTree(list.items);
  const selected = params.get("page") ?? rows[0]?.goal.uuid ?? "";
  const show = (uuid: string | null) => {
    const search = new URLSearchParams(params);
    if (uuid) search.set("page", uuid);
    else search.delete("page");
    setEditing("");
    router.replace(`${pathname}?${search}`, { scroll: false });
  };
  const pick = (uuid: string) => {
    if (uuid === selected) return;
    if (unsaved) setNext(uuid);
    else show(uuid);
  };

  return (
    <div className="grid min-w-0 gap-4 md:grid-cols-[16rem_minmax(0,1fr)]">
      <div className="min-w-0 space-y-3">
        {list.can_edit ? (
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              size="sm"
              disabled={unsaved}
              onClick={() => setAdding({ below: null })}
            >
              <Plus className="size-4" />
              {t("work.wiki.actions.add")}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={unsaved}
              onClick={() => setTrash(true)}
            >
              <Trash2 className="size-4" />
              {t("work.wiki.trash_title")}
            </Button>
          </div>
        ) : null}
        {rows.length ? (
          <nav aria-label={t("work.wiki.tree_label")}>
            <ul className="max-h-[70vh] space-y-0.5 overflow-y-auto">
              {rows.map(({ goal: page, depth }) => (
                <li
                  key={page.uuid}
                  style={{ paddingLeft: `${depth * 0.875}rem` }}
                >
                  <button
                    type="button"
                    aria-current={page.uuid === selected ? "page" : undefined}
                    title={page.title}
                    onClick={() => pick(page.uuid)}
                    className={cn(
                      "hover:bg-muted/50 flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-sm",
                      page.uuid === selected && "bg-muted font-medium",
                    )}
                  >
                    <FileText className="text-muted-foreground size-4 shrink-0" />
                    <span className="truncate">{page.title}</span>
                  </button>
                </li>
              ))}
            </ul>
          </nav>
        ) : null}
      </div>
      <div className="min-w-0">
        {selected ? (
          <WikiPageView
            key={selected}
            uuid={selected}
            items={list.items}
            editing={editing === selected}
            onEditing={(on) => setEditing(on ? selected : "")}
            onUnsaved={setUnsaved}
            onAddBelow={() =>
              setAdding({
                below: list.items.find((one) => one.uuid === selected) ?? null,
              })
            }
            onDeleted={() => show(null)}
          />
        ) : (
          <p className="text-muted-foreground text-sm">
            {t(
              list.can_edit
                ? `work.wiki.empty.${space.scope}`
                : "work.wiki.empty.read_only",
            )}
          </p>
        )}
      </div>
      {adding ? (
        <WikiCreateDialog
          space={space}
          parent={adding.below}
          onClose={() => setAdding(null)}
          onCreated={(page) => {
            setAdding(null);
            show(page.uuid);
            setEditing(page.uuid);
          }}
        />
      ) : null}
      {trash ? (
        <WikiTrashDialog
          space={space}
          canRestore={list.can_edit}
          onClose={() => setTrash(false)}
          onRestored={(page) => {
            setTrash(false);
            show(page.uuid);
          }}
        />
      ) : null}
      <ConfirmDialog
        open={next !== null}
        title={t("work.wiki.leave_title")}
        description={t("work.wiki.leave_text")}
        confirmLabel={t("work.wiki.actions.leave")}
        variant="destructive"
        onCancel={() => setNext(null)}
        onConfirm={() => {
          if (next) show(next);
          setNext(null);
        }}
      />
    </div>
  );
}
