"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useMemo, useState } from "react";
import { FormProvider, useForm } from "react-hook-form";

import { AppInput, AppTextarea } from "@/components/forms";
import { MarkdownContent } from "@/components/markdown/markdown-content";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { usePublishPrivacyNotice } from "@/features/work/hooks/use-privacy";
import { showFormError } from "@/features/work/lib/form-errors";
import {
  createPrivacyNoticeSchema,
  type PrivacyNoticeFormValues,
} from "@/features/work/schemas/privacy-form";
import type {
  WorkPrivacyAudience,
  WorkPrivacyNotice,
} from "@/features/work/types";
import { useLocale } from "@/providers/locale-provider";

/**
 * Publishes a version, starting from the current one. It cannot be changed
 * afterwards, so the text is shown as readers will see it first.
 */
export function PrivacyPublishDialog({
  audience,
  current,
  onClose,
}: {
  audience: WorkPrivacyAudience;
  current?: WorkPrivacyNotice;
  onClose: () => void;
}) {
  const { t } = useLocale();
  const publish = usePublishPrivacyNotice();
  const [preview, setPreview] = useState<PrivacyNoticeFormValues | null>(null);
  const schema = useMemo(() => createPrivacyNoticeSchema(t), [t]);
  const form = useForm<PrivacyNoticeFormValues>({
    resolver: zodResolver(schema),
    defaultValues: { title: current?.title ?? "", body: current?.body ?? "" },
  });
  const submit = form.handleSubmit(async (values) => {
    if (!preview) {
      setPreview(values);
      return;
    }
    try {
      await publish.mutateAsync({ audience, ...values });
      onClose();
    } catch (error) {
      setPreview(null);
      showFormError(
        error,
        form.setError,
        ["title", "body"],
        {},
        t("common.error_generic"),
      );
    }
  });

  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !publish.isPending) onClose();
      }}
    >
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t("work.privacy.publish")}</DialogTitle>
          <DialogDescription>
            {t(`work.privacy.publish_hint_${audience}`)}
          </DialogDescription>
        </DialogHeader>
        <FormProvider {...form}>
          <form
            className="min-w-0 space-y-4"
            noValidate
            onSubmit={(event) => {
              event.preventDefault();
              void submit();
            }}
          >
            {preview ? (
              <>
                <Alert>
                  <AlertDescription>
                    {t("work.privacy.preview_hint")}
                  </AlertDescription>
                </Alert>
                <h3 className="font-semibold">{preview.title}</h3>
                <MarkdownContent markdown={preview.body} className="text-sm" />
              </>
            ) : (
              <>
                <AppInput
                  name="title"
                  label={t("work.privacy.fields.title")}
                  maxLength={200}
                />
                <AppTextarea
                  name="body"
                  label={t("work.privacy.fields.body")}
                  description={t("work.privacy.fields.body_hint")}
                  rows={14}
                />
              </>
            )}
            <DialogFooter>
              <Button
                type="button"
                variant="outline"
                disabled={publish.isPending}
                onClick={() => (preview ? setPreview(null) : onClose())}
              >
                {t(preview ? "work.privacy.edit" : "form.cancel")}
              </Button>
              <Button type="submit" disabled={publish.isPending}>
                {t(preview ? "work.privacy.publish" : "work.privacy.preview")}
              </Button>
            </DialogFooter>
          </form>
        </FormProvider>
      </DialogContent>
    </Dialog>
  );
}
