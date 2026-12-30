"use client";

import {
  FolderGit2,
  Pencil,
  Plus,
  RefreshCw,
  Trash2,
  Unlink,
} from "lucide-react";
import { useState } from "react";

import { AppDialog } from "@/components/dialogs/app-dialog";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import {
  codeMapErrorKey,
  useCodeMap,
  useDeleteCodeModule,
  useExtractCodeMap,
  useLinkCodeRepository,
  useSaveCodeModule,
  useUnlinkCodeRepository,
} from "@/features/work/hooks/use-code-map";
import type { WorkCodeModule, WorkCodeRepository } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

const NAME_MAX = 120;
const DESCRIPTION_MAX = 2000;
const PATHS_MAX = 50;
const OWNERS_MAX = 20;

/** One entry per line, without blanks or repeats. */
function lines(value: string) {
  return [
    ...new Set(
      value
        .split("\n")
        .map((line) => line.trim())
        .filter(Boolean),
    ),
  ];
}

function RepositoryDialog({
  project,
  current,
  onClose,
}: {
  project: string;
  current: WorkCodeRepository | null;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const link = useLinkCodeRepository(project);
  const [repository, setRepository] = useState(current?.repository ?? "");
  const [branch, setBranch] = useState(current?.branch ?? "");
  const submit = () =>
    link.mutate(
      { repository: repository.trim(), branch: branch.trim() },
      {
        onSuccess: () => {
          appToast.success(t("work.code_map.repository.linked"));
          onClose();
        },
      },
    );
  return (
    <AppDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(
        current
          ? "work.code_map.repository.change"
          : "work.code_map.repository.link",
      )}
      description={t("work.code_map.repository.dialog_description")}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button
            type="submit"
            form="code-map-repository"
            disabled={!repository.trim() || link.isPending}
          >
            {t("work.code_map.repository.save")}
          </Button>
        </>
      }
    >
      <form
        id="code-map-repository"
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          submit();
        }}
      >
        <div className="space-y-1">
          <Label htmlFor="code-map-repository-name">
            {t("work.code_map.repository.name")}
          </Label>
          <Input
            id="code-map-repository-name"
            value={repository}
            maxLength={300}
            autoFocus
            onChange={(event) => setRepository(event.target.value)}
          />
          <p className="text-muted-foreground text-xs">
            {t("work.code_map.repository.name_hint")}
          </p>
        </div>
        <div className="space-y-1">
          <Label htmlFor="code-map-repository-branch">
            {t("work.code_map.repository.branch")}
          </Label>
          <Input
            id="code-map-repository-branch"
            value={branch}
            maxLength={255}
            placeholder={t("work.code_map.repository.default_branch")}
            onChange={(event) => setBranch(event.target.value)}
          />
          <p className="text-muted-foreground text-xs">
            {t("work.code_map.repository.branch_hint")}
          </p>
        </div>
        {link.isError ? (
          <p role="alert" className="text-destructive text-sm">
            {isApiError(link.error) && link.error.isValidation
              ? t("work.code_map.repository.invalid")
              : t(codeMapErrorKey(link.error))}
          </p>
        ) : null}
      </form>
    </AppDialog>
  );
}

function ModuleDialog({
  project,
  module,
  onClose,
}: {
  project: string;
  /** Absent when adding one. */
  module: WorkCodeModule | null;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const save = useSaveCodeModule(project);
  const [name, setName] = useState(module?.name ?? "");
  const [description, setDescription] = useState(module?.description ?? "");
  const [paths, setPaths] = useState((module?.paths ?? []).join("\n"));
  const [owners, setOwners] = useState((module?.owners ?? []).join("\n"));
  const pathList = lines(paths);
  const ownerList = lines(owners);
  const tooMany = pathList.length > PATHS_MAX || ownerList.length > OWNERS_MAX;
  const valid = Boolean(name.trim()) && !tooMany;
  const error = save.error;
  return (
    <AppDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={t(
        module
          ? "work.code_map.modules.edit_title"
          : "work.code_map.modules.add_title",
      )}
      description={
        module?.source === "extracted"
          ? t("work.code_map.modules.edit_extracted_hint")
          : undefined
      }
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button
            type="submit"
            form="code-map-module"
            disabled={!valid || save.isPending}
          >
            {t("work.code_map.modules.save")}
          </Button>
        </>
      }
    >
      <form
        id="code-map-module"
        className="space-y-4"
        onSubmit={(event) => {
          event.preventDefault();
          if (!valid) return;
          save.mutate(
            {
              uuid: module?.uuid,
              body: {
                name: name.trim(),
                description: description.trim(),
                paths: pathList,
                owners: ownerList,
              },
            },
            {
              onSuccess: () => {
                appToast.success(
                  t(
                    module
                      ? "work.code_map.modules.updated"
                      : "work.code_map.modules.created",
                  ),
                );
                onClose();
              },
            },
          );
        }}
      >
        <div className="space-y-1">
          <Label htmlFor="code-module-name">
            {t("work.code_map.modules.name")}
          </Label>
          <Input
            id="code-module-name"
            value={name}
            maxLength={NAME_MAX}
            autoFocus
            onChange={(event) => setName(event.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="code-module-description">
            {t("work.code_map.modules.description")}
          </Label>
          <Textarea
            id="code-module-description"
            value={description}
            maxLength={DESCRIPTION_MAX}
            rows={3}
            onChange={(event) => setDescription(event.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="code-module-paths">
            {t("work.code_map.modules.paths")}
          </Label>
          <Textarea
            id="code-module-paths"
            value={paths}
            rows={4}
            className="font-mono text-xs"
            placeholder="backend/internal/modules/work"
            onChange={(event) => setPaths(event.target.value)}
          />
          <p
            className={
              pathList.length > PATHS_MAX
                ? "text-destructive text-xs"
                : "text-muted-foreground text-xs"
            }
          >
            {t("work.code_map.modules.paths_hint", { max: PATHS_MAX })}
          </p>
        </div>
        <div className="space-y-1">
          <Label htmlFor="code-module-owners">
            {t("work.code_map.modules.owners")}
          </Label>
          <Textarea
            id="code-module-owners"
            value={owners}
            rows={3}
            className="font-mono text-xs"
            placeholder="@org/team"
            onChange={(event) => setOwners(event.target.value)}
          />
          <p
            className={
              ownerList.length > OWNERS_MAX
                ? "text-destructive text-xs"
                : "text-muted-foreground text-xs"
            }
          >
            {t("work.code_map.modules.owners_hint", { max: OWNERS_MAX })}
          </p>
        </div>
        {save.isError ? (
          <p role="alert" className="text-destructive text-sm">
            {isApiError(error) && error.status === 409
              ? t("work.code_map.modules.name_taken")
              : t(codeMapErrorKey(error))}
          </p>
        ) : null}
      </form>
    </AppDialog>
  );
}

function ModuleItem({
  module,
  editable,
  onEdit,
  onDelete,
}: {
  module: WorkCodeModule;
  editable: boolean;
  onEdit: () => void;
  onDelete: () => void;
}) {
  const { t } = useLocale();
  return (
    <li className="flex items-start gap-3 py-3">
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex flex-wrap items-center gap-2">
          <p className="truncate text-sm font-medium">{module.name}</p>
          {module.source === "manual" ? (
            <Badge variant="outline" className="font-normal">
              {t("work.code_map.modules.manual")}
            </Badge>
          ) : module.edited ? (
            <Badge variant="secondary" className="font-normal">
              {t("work.code_map.modules.edited")}
            </Badge>
          ) : null}
        </div>
        {module.description ? (
          <p className="text-muted-foreground text-sm whitespace-pre-line">
            {module.description}
          </p>
        ) : null}
        {module.paths.length ? (
          <div className="flex flex-wrap gap-1">
            {module.paths.map((path) => (
              <code
                key={path}
                className="bg-muted rounded px-1.5 py-0.5 font-mono text-xs"
              >
                {path}
              </code>
            ))}
          </div>
        ) : null}
        {module.owners.length ? (
          <p className="text-muted-foreground text-xs">
            {t("work.code_map.modules.owners_list", {
              owners: module.owners.join(", "),
            })}
          </p>
        ) : null}
      </div>
      {editable ? (
        <div className="flex shrink-0 gap-1">
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            aria-label={t("work.code_map.modules.edit_named", {
              name: module.name,
            })}
            onClick={onEdit}
          >
            <Pencil className="size-4" />
          </Button>
          <Button
            type="button"
            size="icon-sm"
            variant="ghost"
            className="text-destructive"
            aria-label={t("work.code_map.modules.delete_named", {
              name: module.name,
            })}
            onClick={onDelete}
          >
            <Trash2 className="size-4" />
          </Button>
        </div>
      ) : null}
    </li>
  );
}

/**
 * The repository and module map of a project (CF-292). Nothing is shown while
 * the organization has the code map off.
 */
export function ProjectCodeMapCard({
  project,
  archived,
}: {
  project: string;
  archived: boolean;
}) {
  const { t, locale } = useLocale();
  const query = useCodeMap(project);
  const extract = useExtractCodeMap(project);
  const unlink = useUnlinkCodeRepository(project);
  const remove = useDeleteCodeModule(project);
  const [linking, setLinking] = useState(false);
  const [unlinking, setUnlinking] = useState(false);
  const [editing, setEditing] = useState<WorkCodeModule | "new" | null>(null);
  const [removing, setRemoving] = useState<WorkCodeModule | null>(null);

  if (!query.on || (!query.data && !query.isError)) return null;
  const map = query.data;
  const repository = map?.repository ?? null;
  const modules = map?.modules ?? [];
  const editable = Boolean(map?.can_manage) && !archived;

  return (
    <EntitySectionCard
      title={t("work.code_map.title")}
      description={t("work.code_map.description")}
      badge={map ? modules.length : undefined}
      actions={
        editable ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => setEditing("new")}
          >
            <Plus className="size-4" />
            {t("work.code_map.modules.add")}
          </Button>
        ) : null
      }
    >
      {query.isError ? (
        <p role="alert" className="text-destructive py-4 text-sm">
          {t("work.code_map.load_failed")}
        </p>
      ) : (
        <div className="space-y-4">
          <div className="flex flex-col gap-3 rounded-md border p-3 sm:flex-row sm:items-center">
            <FolderGit2 className="text-muted-foreground hidden size-5 shrink-0 sm:block" />
            <div className="min-w-0 flex-1">
              {repository ? (
                <>
                  <p className="truncate text-sm font-medium">
                    {repository.repository}
                    <span className="text-muted-foreground font-normal">
                      {" · "}
                      {repository.branch ||
                        t("work.code_map.repository.default_branch")}
                    </span>
                  </p>
                  <p className="text-muted-foreground text-xs">
                    {repository.extracted_at
                      ? t("work.code_map.repository.extracted", {
                          date: datetime(
                            repository.extracted_at,
                            undefined,
                            locale,
                          ),
                          commit: repository.commit.slice(0, 7),
                        })
                      : t("work.code_map.repository.never_extracted")}
                  </p>
                </>
              ) : (
                <p className="text-muted-foreground text-sm">
                  {t("work.code_map.repository.none")}
                </p>
              )}
            </div>
            {editable ? (
              <div className="flex shrink-0 flex-wrap gap-2">
                {repository ? (
                  <Button
                    type="button"
                    size="sm"
                    disabled={extract.isPending}
                    onClick={() =>
                      extract.mutate(undefined, {
                        onSuccess: (result) => {
                          appToast.success(
                            t("work.code_map.extract.done", {
                              added: result.added,
                              updated: result.updated,
                              removed: result.removed,
                              kept: result.kept,
                            }),
                            result.truncated
                              ? {
                                  description: t(
                                    "work.code_map.extract.truncated",
                                  ),
                                }
                              : undefined,
                          );
                        },
                      })
                    }
                  >
                    <RefreshCw
                      className={
                        extract.isPending ? "size-4 animate-spin" : "size-4"
                      }
                    />
                    {t("work.code_map.extract.action")}
                  </Button>
                ) : null}
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => setLinking(true)}
                >
                  {t(
                    repository
                      ? "work.code_map.repository.change"
                      : "work.code_map.repository.link",
                  )}
                </Button>
                {repository ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="ghost"
                    className="text-destructive"
                    onClick={() => setUnlinking(true)}
                  >
                    <Unlink className="size-4" />
                    {t("work.code_map.repository.unlink")}
                  </Button>
                ) : null}
              </div>
            ) : null}
          </div>
          {repository ? (
            <p className="text-muted-foreground text-xs">
              {t("work.code_map.repository.app_hint")}
            </p>
          ) : null}
          {modules.length ? (
            <ul className="divide-y">
              {modules.map((module) => (
                <ModuleItem
                  key={module.uuid}
                  module={module}
                  editable={editable}
                  onEdit={() => setEditing(module)}
                  onDelete={() => setRemoving(module)}
                />
              ))}
            </ul>
          ) : (
            <p className="text-muted-foreground py-4 text-center text-sm">
              {t("work.code_map.modules.empty")}
            </p>
          )}
        </div>
      )}

      {linking ? (
        <RepositoryDialog
          project={project}
          current={repository}
          onClose={() => setLinking(false)}
        />
      ) : null}
      {editing ? (
        <ModuleDialog
          project={project}
          module={editing === "new" ? null : editing}
          onClose={() => setEditing(null)}
        />
      ) : null}
      <ConfirmDialog
        open={unlinking}
        title={t("work.code_map.repository.unlink_title", {
          name: repository?.repository ?? "",
        })}
        description={t("work.code_map.repository.unlink_description")}
        confirmLabel={t("work.code_map.repository.unlink")}
        variant="destructive"
        isPending={unlink.isPending}
        onCancel={() => setUnlinking(false)}
        onConfirm={() =>
          unlink.mutate(undefined, {
            onSuccess: () =>
              appToast.success(t("work.code_map.repository.unlinked")),
            onSettled: () => setUnlinking(false),
          })
        }
      />
      <ConfirmDialog
        open={Boolean(removing)}
        title={t("work.code_map.modules.delete_title", {
          name: removing?.name ?? "",
        })}
        description={t("work.code_map.modules.delete_description")}
        confirmLabel={t("work.code_map.modules.delete")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setRemoving(null)}
        onConfirm={() => {
          if (!removing) return;
          remove.mutate(removing.uuid, {
            onSuccess: () =>
              appToast.success(t("work.code_map.modules.deleted")),
            onSettled: () => setRemoving(null),
          });
        }}
      />
    </EntitySectionCard>
  );
}
