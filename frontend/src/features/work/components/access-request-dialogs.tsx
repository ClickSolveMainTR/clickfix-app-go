"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { type ReactNode, useMemo } from "react";
import { FormProvider, useForm } from "react-hook-form";

import { AppInput, AppSelect, AppTextarea } from "@/components/forms";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  useApproveAccess,
  useRejectAccess,
  useRequestAccess,
} from "@/features/work/hooks/use-access";
import {
  grantableRoles,
  type RequestRole,
} from "@/features/work/lib/access-request";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  type AccessApprovalFormValues,
  type AccessRejectionFormValues,
  type AccessRequestFormValues,
  createAccessApprovalSchema,
  createAccessRejectionSchema,
  createAccessRequestSchema,
} from "@/features/work/schemas/access-form";
import type { WorkAccessRequest } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";

/** A form in a dialog; also used for chat reviews (TMS-64). */
export function FormDialog({
  title,
  description,
  submitLabel,
  destructive,
  busy,
  onSubmit,
  onClose,
  children,
}: {
  title: string;
  description: string;
  submitLabel: string;
  destructive?: boolean;
  busy: boolean;
  onSubmit: () => void;
  onClose: () => void;
  children: ReactNode;
}) {
  const { t } = useLocale();
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) onClose();
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          noValidate
          onSubmit={(event) => {
            event.preventDefault();
            onSubmit();
          }}
        >
          {children}
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={busy}
              onClick={onClose}
            >
              {t("form.cancel")}
            </Button>
            <Button
              type="submit"
              variant={destructive ? "destructive" : "default"}
              disabled={busy}
            >
              {submitLabel}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function RoleAndDays({
  roles,
  daysHint,
}: {
  roles: RequestRole[];
  daysHint: string;
}) {
  const { t } = useLocale();
  return (
    <>
      <AppSelect
        name="role"
        label={t("work.projects.members.role")}
        disabled={roles.length === 1}
        options={roles.map((role) => ({
          value: role,
          label: t(`work.projects.roles.${role}`),
        }))}
      />
      <AppInput
        name="duration_days"
        type="number"
        min={1}
        max={30}
        label={t("work.approvals.days")}
        description={daysHint}
      />
    </>
  );
}

/** Asks for temporary access to a project (TMS-62). */
export function AccessRequestDialog({
  project,
  roles,
  onClose,
  onSent,
}: {
  /** The uuid; whether there is such a project is never said. */
  project: string;
  roles: RequestRole[];
  onClose: () => void;
  onSent: () => void;
}) {
  const { t } = useLocale();
  const request = useRequestAccess();
  const schema = useMemo(() => createAccessRequestSchema(t), [t]);
  const form = useForm<AccessRequestFormValues>({
    resolver: zodResolver(schema),
    defaultValues: { role: roles[0], duration_days: "7", reason: "" },
  });
  const submit = form.handleSubmit(async (values) => {
    try {
      await request.mutateAsync({
        project,
        body: { ...values, duration_days: Number(values.duration_days) },
      });
      onSent();
    } catch (error) {
      showFormError(
        error,
        form.setError,
        ["role", "duration_days", "reason"],
        {},
        t("common.error_generic"),
      );
    }
  });
  return (
    <FormProvider {...form}>
      <FormDialog
        title={t("work.approvals.request_title")}
        description={t("work.approvals.request_description")}
        submitLabel={t("work.approvals.send")}
        busy={form.formState.isSubmitting}
        onSubmit={() => void submit()}
        onClose={onClose}
      >
        <RoleAndDays
          roles={roles}
          daysHint={t("work.approvals.request_days_hint")}
        />
        <AppTextarea
          name="reason"
          label={t("work.approvals.reason")}
          description={t("work.approvals.reason_hint")}
          rows={3}
        />
      </FormDialog>
    </FormProvider>
  );
}

const requestText = (request: WorkAccessRequest) => ({
  name: `${request.user.name} ${request.user.surname}`.trim(),
  project: request.project?.name ?? "",
});

/** Gives the access, or less than was asked for. */
export function ApproveAccessDialog({
  request,
  onClose,
}: {
  request: WorkAccessRequest;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const approve = useApproveAccess();
  const schema = useMemo(() => createAccessApprovalSchema(t), [t]);
  const form = useForm<AccessApprovalFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      role: request.role,
      duration_days: String(request.duration_days),
    },
  });
  const submit = form.handleSubmit(async (values) => {
    try {
      await approve.mutateAsync({
        uuid: request.uuid,
        body: {
          role: values.role,
          duration_days: Number(values.duration_days),
        },
      });
      onClose();
    } catch (error) {
      // An approval never takes away from the access the person has by now.
      const less = isApiError(error)
        ? error.details.find(
            ({ code }) => code === "lowers" || code === "shortens",
          )?.code
        : undefined;
      if (less) {
        form.setError(less === "lowers" ? "role" : "duration_days", {
          type: "server",
          message: t(`work.approvals.${less}`),
        });
        return;
      }
      showFormError(
        error,
        form.setError,
        ["role", "duration_days"],
        {},
        t("common.error_generic"),
      );
    }
  });
  return (
    <FormProvider {...form}>
      <FormDialog
        title={t("work.approvals.approve_title")}
        description={t(
          "work.approvals.approve_description",
          requestText(request),
        )}
        submitLabel={t("work.approvals.approve")}
        busy={form.formState.isSubmitting}
        onSubmit={() => void submit()}
        onClose={onClose}
      >
        <RoleAndDays
          roles={grantableRoles(request.role)}
          daysHint={t("work.approvals.approve_days_hint")}
        />
      </FormDialog>
    </FormProvider>
  );
}

export function RejectAccessDialog({
  request,
  onClose,
}: {
  request: WorkAccessRequest;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const reject = useRejectAccess();
  const schema = useMemo(() => createAccessRejectionSchema(t), [t]);
  const form = useForm<AccessRejectionFormValues>({
    resolver: zodResolver(schema),
    defaultValues: { reason: "" },
  });
  const submit = form.handleSubmit(async (body) => {
    try {
      await reject.mutateAsync({ uuid: request.uuid, body });
      onClose();
    } catch (error) {
      showFormError(
        error,
        form.setError,
        ["reason"],
        {},
        t("common.error_generic"),
      );
    }
  });
  return (
    <FormProvider {...form}>
      <FormDialog
        title={t("work.approvals.reject_title")}
        description={t(
          "work.approvals.reject_description",
          requestText(request),
        )}
        submitLabel={t("work.approvals.reject")}
        destructive
        busy={form.formState.isSubmitting}
        onSubmit={() => void submit()}
        onClose={onClose}
      >
        <AppTextarea
          name="reason"
          label={t("work.approvals.reason")}
          description={t("work.approvals.reject_reason_hint")}
          rows={3}
        />
      </FormDialog>
    </FormProvider>
  );
}
