"use client";

import { Copy, Plus, Trash2 } from "lucide-react";
import { useState } from "react";

import { Loading } from "@/components/common/loading";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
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
  useLinkRepository,
  useProjectRepositories,
  useUnlinkRepository,
} from "@/features/work/hooks/use-projects";
import type {
  WorkGitRepository,
  WorkLinkedGitRepository,
} from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

function Copyable({ label, value }: { label: string; value: string }) {
  const { t } = useLocale();
  return (
    <div className="space-y-1">
      <Label>{label}</Label>
      <div className="flex gap-2">
        <Input readOnly value={value} aria-label={label} />
        <Button
          type="button"
          variant="outline"
          size="icon"
          aria-label={`${t("work.projects.repositories.copy")}: ${label}`}
          onClick={async () => {
            await navigator.clipboard.writeText(value);
            appToast.success(t("work.projects.repositories.copied"));
          }}
        >
          <Copy className="size-4" />
        </Button>
      </div>
    </div>
  );
}

function LinkForm({
  project,
  onClose,
  onLinked,
}: {
  project: string;
  onClose: () => void;
  onLinked: (linked: WorkLinkedGitRepository) => void;
}) {
  const { t } = useLocale();
  const link = useLinkRepository(project);
  const [name, setName] = useState("");
  const code = isApiError(link.error) ? link.error.status : 0;
  return (
    <form
      className="space-y-4"
      onSubmit={(event) => {
        event.preventDefault();
        link.mutate(name, { onSuccess: onLinked });
      }}
    >
      <div className="space-y-1">
        <Label htmlFor="repository">
          {t("work.projects.repositories.name")}
        </Label>
        <Input
          id="repository"
          value={name}
          maxLength={300}
          autoFocus
          onChange={(event) => setName(event.target.value)}
        />
        <p className="text-muted-foreground text-xs">
          {t("work.projects.repositories.name_hint")}
        </p>
        {link.isError ? (
          <p role="alert" className="text-destructive text-sm">
            {code === 409
              ? t("work.projects.repositories.taken")
              : code === 400 || code === 422
                ? t("work.projects.repositories.invalid")
                : t("common.error_generic")}
          </p>
        ) : null}
      </div>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t("form.cancel")}
        </Button>
        <Button type="submit" disabled={!name.trim() || link.isPending}>
          {t("work.projects.repositories.add")}
        </Button>
      </DialogFooter>
    </form>
  );
}

/** Git repositories of a project, above its environments (TMS-54). */
export function ProjectRepositoriesCard({
  project,
  readOnly,
}: {
  project: string;
  readOnly: boolean;
}) {
  const { t, locale } = useLocale();
  const query = useProjectRepositories(project, true);
  const unlink = useUnlinkRepository(project);
  const [adding, setAdding] = useState(false);
  const [linked, setLinked] = useState<WorkLinkedGitRepository | null>(null);
  const [removing, setRemoving] = useState<WorkGitRepository | null>(null);
  const close = () => {
    setAdding(false);
    setLinked(null);
  };
  const items = query.data ?? [];

  return (
    <EntitySectionCard
      title={t("work.projects.repositories.title")}
      description={t("work.projects.repositories.description")}
      badge={items.length}
      actions={
        readOnly ? null : (
          <Button type="button" size="sm" onClick={() => setAdding(true)}>
            <Plus className="size-4" />
            {t("work.projects.repositories.add")}
          </Button>
        )
      }
    >
      {query.isError ? (
        <p role="alert" className="text-destructive py-4 text-sm">
          {t("work.projects.repositories.load_failed")}
        </p>
      ) : !query.data ? (
        <Loading label={t("common.loading")} />
      ) : items.length ? (
        <ul className="divide-y">
          {items.map((repository) => (
            <li key={repository.uuid} className="flex items-center gap-3 py-3">
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">
                  {repository.repository}
                </p>
                <p className="text-muted-foreground text-xs">
                  {repository.last_delivery_at
                    ? t("work.projects.repositories.last_delivery", {
                        date: new Date(
                          repository.last_delivery_at,
                        ).toLocaleString(locale),
                      })
                    : t("work.projects.repositories.never")}
                </p>
              </div>
              {readOnly ? null : (
                <Button
                  type="button"
                  size="icon-sm"
                  variant="ghost"
                  className="text-destructive"
                  aria-label={t("work.projects.repositories.unlink_named", {
                    name: repository.repository,
                  })}
                  onClick={() => setRemoving(repository)}
                >
                  <Trash2 className="size-4" />
                </Button>
              )}
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-muted-foreground py-6 text-center text-sm">
          {t("work.projects.repositories.empty")}
        </p>
      )}

      <Dialog
        open={adding}
        onOpenChange={(open) => {
          if (!open) close();
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {linked
                ? t("work.projects.repositories.webhook_title")
                : t("work.projects.repositories.add")}
            </DialogTitle>
            <DialogDescription>
              {linked
                ? t("work.projects.repositories.webhook_description")
                : t("work.projects.repositories.description")}
            </DialogDescription>
          </DialogHeader>
          {linked ? (
            <div className="space-y-4">
              <Copyable
                label={t("work.projects.repositories.webhook_url")}
                value={`${window.location.origin}/api/v1/webhooks/work/git/${linked.uuid}`}
              />
              <Copyable
                label={t("work.projects.repositories.webhook_secret")}
                value={linked.webhook_secret}
              />
              <p className="text-muted-foreground text-sm">
                {t("work.projects.repositories.content_type")}
              </p>
              <DialogFooter>
                <Button type="button" onClick={close}>
                  {t("work.projects.repositories.done")}
                </Button>
              </DialogFooter>
            </div>
          ) : (
            <LinkForm project={project} onClose={close} onLinked={setLinked} />
          )}
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(removing)}
        title={t("work.projects.repositories.unlink_title", {
          name: removing?.repository ?? "",
        })}
        description={t("work.projects.repositories.unlink_description")}
        confirmLabel={t("work.projects.repositories.unlink")}
        variant="destructive"
        isPending={unlink.isPending}
        onCancel={() => setRemoving(null)}
        onConfirm={() => {
          if (!removing) return;
          unlink.mutate(removing.uuid, { onSettled: () => setRemoving(null) });
        }}
      />
    </EntitySectionCard>
  );
}
