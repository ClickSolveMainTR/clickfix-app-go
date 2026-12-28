"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useCallback, useMemo } from "react";
import { FormProvider, useForm } from "react-hook-form";

import {
  AppCombobox,
  AppDatePicker,
  AppSelect,
  AppTextarea,
} from "@/components/forms";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import { FormDialog } from "@/features/work/components/access-request-dialogs";
import {
  useCreateChatReview,
  useRejectChatReview,
} from "@/features/work/hooks/use-chat-reviews";
import { defaultRange, rangeToApi } from "@/features/work/lib/chat-review";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  type AccessRejectionFormValues,
  CHAT_REVIEW_HOURS,
  type ChatReviewFormValues,
  createAccessRejectionSchema,
  createChatReviewSchema,
} from "@/features/work/schemas/access-form";
import { chatReviewsService } from "@/features/work/services/chat-reviews.service";
import type { WorkChatReview } from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

/** Asks to read a channel (TMS-64). */
export function ChatReviewRequestDialog({ onClose }: { onClose: () => void }) {
  const { t } = useLocale();
  const slug = useActiveOrganization().active?.slug ?? "";
  const create = useCreateChatReview();
  const schema = useMemo(() => createChatReviewSchema(t), [t]);
  const form = useForm<ChatReviewFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      channel_uuid: "",
      ...defaultRange(),
      duration_hours: "24",
      reason: "",
    },
  });
  const loadChannels = useCallback(
    async (query: string) =>
      (await chatReviewsService.channels(slug, query)).items.map((channel) => ({
        value: channel.uuid,
        label: channel.title,
        description: t(`work.chat_reviews.scopes.${channel.scope}`),
      })),
    [slug, t],
  );
  const submit = form.handleSubmit(async (values) => {
    try {
      await create.mutateAsync({
        channel_uuid: values.channel_uuid,
        ...rangeToApi(values),
        duration_hours: Number(values.duration_hours),
        reason: values.reason,
      });
      onClose();
    } catch (error) {
      showFormError(
        error,
        form.setError,
        ["channel_uuid", "from", "to", "duration_hours", "reason"],
        {},
        t("common.error_generic"),
      );
    }
  });
  return (
    <FormProvider {...form}>
      <FormDialog
        title={t("work.chat_reviews.request_title")}
        description={t("work.chat_reviews.request_description")}
        submitLabel={t("work.approvals.send")}
        busy={form.formState.isSubmitting}
        onSubmit={() => void submit()}
        onClose={onClose}
      >
        <AppCombobox
          name="channel_uuid"
          label={t("work.chat_reviews.channel")}
          description={t("work.chat_reviews.channel_hint")}
          loadOptions={loadChannels}
        />
        <div className="grid gap-4 sm:grid-cols-2">
          <AppDatePicker name="from" label={t("work.chat_reviews.from")} />
          <AppDatePicker name="to" label={t("work.chat_reviews.to")} />
        </div>
        <AppSelect
          name="duration_hours"
          label={t("work.chat_reviews.duration")}
          description={t("work.chat_reviews.duration_hint")}
          options={CHAT_REVIEW_HOURS.map((value) => ({
            value,
            label: t("work.chat_reviews.hours", { count: value }),
          }))}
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

export function RejectChatReviewDialog({
  review,
  onClose,
}: {
  review: WorkChatReview;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const reject = useRejectChatReview();
  const schema = useMemo(() => createAccessRejectionSchema(t), [t]);
  const form = useForm<AccessRejectionFormValues>({
    resolver: zodResolver(schema),
    defaultValues: { reason: "" },
  });
  const submit = form.handleSubmit(async (body) => {
    try {
      await reject.mutateAsync({ uuid: review.uuid, body });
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
        description={t("work.chat_reviews.reject_description", {
          name: `${review.user.name} ${review.user.surname}`.trim(),
        })}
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
