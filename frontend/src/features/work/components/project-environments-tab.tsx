"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { Pencil, Plus, Trash2 } from "lucide-react";
import { useMemo, useState } from "react";
import { FormProvider, useForm } from "react-hook-form";

import { ErrorState } from "@/components/common/error-state";
import { ConfirmDialog } from "@/components/dialogs/confirm-dialog";
import { EntitySectionCard } from "@/components/entity";
import { AppInput, AppSelect } from "@/components/forms";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { EnvironmentMonitors } from "@/features/work/components/environment-monitors";
import {
  useDeleteEnvironment,
  useProjectMonitors,
  useSaveEnvironment,
} from "@/features/work/hooks/use-projects";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  createEnvironmentSchema,
  ENVIRONMENT_KINDS,
  environmentToForm,
  type EnvironmentFormValues,
} from "@/features/work/schemas/environment-form";
import type {
  WorkProjectDetail,
  WorkProjectEnvironment,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

function EnvironmentForm({
  project,
  environment,
  onClose,
}: {
  project: string;
  environment?: WorkProjectEnvironment;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const save = useSaveEnvironment(project);
  const schema = useMemo(() => createEnvironmentSchema(t), [t]);
  const form = useForm<EnvironmentFormValues>({
    resolver: zodResolver(schema),
    defaultValues: environmentToForm(environment),
  });
  const submit = form.handleSubmit(async (body) => {
    try {
      await save.mutateAsync({ uuid: environment?.uuid, body });
      onClose();
    } catch (error) {
      showFormError(
        error,
        form.setError,
        ["name", "kind", "url"],
        { name: t("work.projects.validation.env_name_taken") },
        t("common.error_generic"),
      );
    }
  });
  return (
    <FormProvider {...form}>
      <form className="space-y-4" onSubmit={submit} noValidate>
        <AppInput
          name="name"
          label={t("work.projects.environments.name")}
          placeholder={t("work.projects.environments.name_placeholder")}
          maxLength={80}
          autoFocus
        />
        <AppSelect
          name="kind"
          label={t("work.projects.environments.kind")}
          options={ENVIRONMENT_KINDS.map((value) => ({
            value,
            label: t(`work.projects.environments.kinds.${value}`),
          }))}
        />
        <AppInput
          name="url"
          type="url"
          label={t("work.projects.environments.url")}
          placeholder="https://"
          description={t("work.projects.environments.url_hint")}
        />
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t("form.cancel")}
          </Button>
          <Button type="submit" disabled={form.formState.isSubmitting}>
            {t("work.projects.actions.save")}
          </Button>
        </DialogFooter>
      </form>
    </FormProvider>
  );
}

/** "Ortamlar" tab: where the project runs (live, test, development). */
export function ProjectEnvironmentsTab({
  project,
  canManage,
}: {
  project: WorkProjectDetail;
  canManage: boolean;
}) {
  const { t } = useLocale();
  const remove = useDeleteEnvironment(project.uuid);
  const monitors = useProjectMonitors(project.uuid);
  const [editing, setEditing] = useState<WorkProjectEnvironment | "new" | null>(
    null,
  );
  const [removing, setRemoving] = useState<WorkProjectEnvironment | null>(null);
  const close = () => setEditing(null);

  return (
    <EntitySectionCard
      title={t("work.projects.environments.title")}
      description={t("work.projects.environments.description")}
      badge={project.environments.length}
      actions={
        canManage ? (
          <Button type="button" size="sm" onClick={() => setEditing("new")}>
            <Plus className="size-4" />
            {t("work.projects.environments.add")}
          </Button>
        ) : null
      }
    >
      {monitors.isError && !monitors.data ? (
        <ErrorState
          className="py-6"
          title={t("common.error_generic")}
          onRetry={() => void monitors.refetch()}
        />
      ) : null}
      {project.environments.length ? (
        <ul className="divide-y">
          {project.environments.map((environment) => (
            <li
              key={environment.uuid}
              className="flex flex-wrap items-center gap-3 py-3"
            >
              <Badge variant="secondary">
                {t(`work.projects.environments.kinds.${environment.kind}`)}
              </Badge>
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">
                  {environment.name}
                </p>
                {environment.url ? (
                  <a
                    href={environment.url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="text-muted-foreground block truncate text-xs underline-offset-4 hover:underline"
                  >
                    {environment.url}
                  </a>
                ) : null}
              </div>
              {canManage ? (
                <div className="flex gap-1">
                  <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    aria-label={t("work.projects.environments.edit_named", {
                      name: environment.name,
                    })}
                    onClick={() => setEditing(environment)}
                  >
                    <Pencil className="size-4" />
                  </Button>
                  <Button
                    type="button"
                    size="icon-sm"
                    variant="ghost"
                    className="text-destructive"
                    aria-label={t("work.projects.environments.remove_named", {
                      name: environment.name,
                    })}
                    onClick={() => setRemoving(environment)}
                  >
                    <Trash2 className="size-4" />
                  </Button>
                </div>
              ) : null}
              <EnvironmentMonitors
                project={project.uuid}
                environment={environment.uuid}
                name={environment.name}
                monitors={(monitors.data ?? []).filter(
                  (m) => m.environment_uuid === environment.uuid,
                )}
                canManage={canManage}
              />
            </li>
          ))}
        </ul>
      ) : (
        <p className="text-muted-foreground py-6 text-center text-sm">
          {t("work.projects.environments.empty")}
        </p>
      )}

      <Dialog
        open={editing !== null}
        onOpenChange={(open) => {
          if (!open) close();
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>
              {editing === "new"
                ? t("work.projects.environments.add")
                : t("work.projects.environments.edit")}
            </DialogTitle>
            <DialogDescription>
              {t("work.projects.environments.description")}
            </DialogDescription>
          </DialogHeader>
          {editing ? (
            <EnvironmentForm
              project={project.uuid}
              environment={editing === "new" ? undefined : editing}
              onClose={close}
            />
          ) : null}
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(removing)}
        title={t("work.projects.environments.remove_title", {
          name: removing?.name ?? "",
        })}
        description={t("work.projects.environments.remove_description")}
        confirmLabel={t("work.projects.environments.remove")}
        variant="destructive"
        isPending={remove.isPending}
        onCancel={() => setRemoving(null)}
        onConfirm={() => {
          if (!removing) return;
          remove.mutate(removing.uuid, { onSettled: () => setRemoving(null) });
        }}
      />
    </EntitySectionCard>
  );
}
