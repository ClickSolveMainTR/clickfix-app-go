"use client";

import { useMutation } from "@tanstack/react-query";
import { useMemo, useState } from "react";

import { AppForm, AppInput } from "@/components/forms";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { AuthCard } from "@/features/auth/components/auth-card";
import { usePortalSignIn } from "@/features/work/hooks/use-portal";
import { portalErrorKey } from "@/features/work/lib/portal-errors";
import {
  createPortalCodeSchema,
  createPortalEmailSchema,
} from "@/features/work/schemas/portal-form";
import { portalService } from "@/features/work/services/portal.service";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

function Refused({ error }: { error: unknown }) {
  const { t } = useLocale();
  if (!error) return null;
  return (
    <Alert variant="destructive">
      <AlertDescription>{t(portalErrorKey(error))}</AlertDescription>
    </Alert>
  );
}

/** Sign-in with a mailed code; the answer never says whether an account exists. */
export function PortalSignIn({ organization }: { organization: string }) {
  const { t } = useLocale();
  const emailSchema = useMemo(() => createPortalEmailSchema(t), [t]);
  const codeSchema = useMemo(() => createPortalCodeSchema(t), [t]);
  const [email, setEmail] = useState("");
  const send = useMutation({
    mutationFn: (address: string) =>
      portalService.requestCode(organization, address),
    onSuccess: (_, address) => setEmail(address),
  });
  const signIn = usePortalSignIn(organization);

  if (!email) {
    return (
      <AuthCard
        title={t("work.portal.title")}
        description={t("work.portal.sign_in.email_hint")}
      >
        <AppForm<{ email: string }>
          key="email"
          className="space-y-4"
          schema={emailSchema}
          defaultValues={{ email: "" }}
          warnOnUnsaved={false}
          onSubmit={(values) => send.mutate(values.email)}
        >
          <AppInput
            name="email"
            type="email"
            label={t("work.portal.invite.email")}
            autoComplete="email"
            maxLength={254}
            autoFocus
          />
          <Refused error={send.error} />
          <Button type="submit" className="w-full" disabled={send.isPending}>
            {t("work.portal.sign_in.send")}
          </Button>
        </AppForm>
      </AuthCard>
    );
  }

  return (
    <AuthCard
      title={t("work.portal.sign_in.code_title")}
      description={t("work.portal.sign_in.code_hint", { email })}
    >
      <AppForm<{ code: string }>
        key="code"
        className="space-y-4"
        schema={codeSchema}
        defaultValues={{ code: "" }}
        warnOnUnsaved={false}
        onSubmit={({ code }) => signIn.mutate({ email, code })}
      >
        <AppInput
          name="code"
          label={t("work.portal.sign_in.code")}
          inputMode="numeric"
          autoComplete="one-time-code"
          maxLength={12}
          autoFocus
        />
        <Refused error={signIn.error ?? send.error} />
        <Button type="submit" className="w-full" disabled={signIn.isPending}>
          {t("work.portal.sign_in.submit")}
        </Button>
        <div className="flex flex-wrap justify-between gap-2">
          <Button
            type="button"
            variant="link"
            className="h-auto p-0"
            onClick={() => {
              send.reset();
              signIn.reset();
              setEmail("");
            }}
          >
            {t("work.portal.sign_in.other_email")}
          </Button>
          <Button
            type="button"
            variant="link"
            className="h-auto p-0"
            disabled={send.isPending}
            onClick={() => {
              signIn.reset();
              send.mutate(email, {
                onSuccess: () =>
                  appToast.success(t("work.portal.sign_in.resent")),
              });
            }}
          >
            {t("work.portal.sign_in.resend")}
          </Button>
        </div>
      </AppForm>
    </AuthCard>
  );
}
