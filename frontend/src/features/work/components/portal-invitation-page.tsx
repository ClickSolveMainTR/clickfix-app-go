"use client";

import { useMutation, useQuery } from "@tanstack/react-query";
import { CheckCircle2 } from "lucide-react";
import Link from "next/link";
import { useMemo, type ReactNode } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { AppForm, AppInput } from "@/components/forms";
import { LocaleSwitch } from "@/components/layout/locale-switch";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { routes } from "@/config/routes";
import { AuthCard } from "@/features/auth/components/auth-card";
import { createPortalNameSchema } from "@/features/work/schemas/customer-form";
import { portalInvitationService } from "@/features/work/services/customers.service";
import { isApiError } from "@/lib/api/client";
import { date } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** Problems that end the link; anything else can be tried again. */
const CLOSED: Record<string, string> = {
  expired: "expired",
  INVITATION_EXPIRED: "expired",
  accepted: "used",
  INVITATION_USED: "used",
  PORTAL_ACCOUNT_CLOSED: "closed",
  NOT_FOUND: "not_found",
};

function closedBy(error: unknown) {
  if (!isApiError(error)) return undefined;
  return error.isNotFound ? "not_found" : CLOSED[error.code];
}

/**
 * `/portal/{organization}/invite/{token}`: a customer accepts the invitation
 * to a project and opens their portal account (TMS-45). It signs nobody in:
 * the portal asks for a mailed code (TMS-47).
 */
export function PortalInvitationPage({
  organization,
  token,
}: {
  organization: string;
  token: string;
}) {
  const { t, locale } = useLocale();
  const schema = useMemo(() => createPortalNameSchema(t), [t]);
  const preview = useQuery({
    queryKey: ["portal", organization, "invitation", token],
    queryFn: () => portalInvitationService.preview(organization, token),
    retry: false,
    // The page already knows the outcome once the link is used.
    refetchOnWindowFocus: false,
  });
  const accept = useMutation({
    mutationFn: (name: string) =>
      portalInvitationService.accept(organization, token, name),
  });
  const data = preview.data;
  const closed =
    closedBy(preview.error) ??
    closedBy(accept.error) ??
    (data ? CLOSED[data.status] : undefined);

  const enter = (
    <Button asChild className="w-full">
      <Link href={routes.portal.home(organization)}>
        {t("work.portal.invite.enter")}
      </Link>
    </Button>
  );
  let body: ReactNode;
  if (preview.isLoading) {
    body = <Loading label={t("common.loading")} />;
  } else if (accept.isSuccess) {
    body = (
      <AuthCard
        title={t("work.portal.invite.done_title")}
        description={t("work.portal.invite.done_body", {
          organization: data?.organization.name ?? "",
          email: data?.email_masked ?? "",
        })}
      >
        <div className="space-y-6">
          <CheckCircle2 className="text-primary mx-auto size-10" aria-hidden />
          {enter}
        </div>
      </AuthCard>
    );
  } else if (closed) {
    body = (
      <AuthCard title={t(`work.portal.invite.${closed}_title`)}>
        <p className="text-muted-foreground text-center text-sm">
          {t(`work.portal.invite.${closed}_body`)}
        </p>
        {closed === "used" ? <div className="mt-6">{enter}</div> : null}
      </AuthCard>
    );
  } else if (!data) {
    body = (
      <ErrorState
        title={t("common.error_generic")}
        description={t("work.portal.invite.load_failed")}
        onRetry={() => void preview.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  } else {
    const submit = (
      <Button type="submit" className="w-full" disabled={accept.isPending}>
        {t(
          data.has_account
            ? "work.portal.invite.join"
            : "work.portal.invite.open_account",
        )}
      </Button>
    );
    const failed = accept.isError ? (
      <Alert variant="destructive">
        <AlertTitle>{t("common.error_generic")}</AlertTitle>
        <AlertDescription>{t("work.portal.invite.failed")}</AlertDescription>
      </Alert>
    ) : null;
    body = (
      <AuthCard
        title={data.organization.name}
        description={t("work.portal.invite.description", {
          project: data.project,
        })}
        footer={t("work.portal.invite.expires", {
          date: date(data.expires_at, undefined, locale),
        })}
      >
        <div className="space-y-4">
          <p className="bg-muted/50 rounded-md border px-3 py-2 text-sm">
            <span className="text-muted-foreground">
              {t("work.portal.invite.email")}:{" "}
            </span>
            <span className="font-medium">{data.email_masked}</span>
          </p>
          {data.has_account ? (
            <form
              className="space-y-4"
              onSubmit={(event) => {
                event.preventDefault();
                accept.mutate("");
              }}
            >
              {failed}
              {submit}
            </form>
          ) : (
            <AppForm<{ name: string }>
              className="space-y-4"
              schema={schema}
              defaultValues={{ name: "" }}
              onSubmit={({ name }) => accept.mutate(name)}
            >
              <AppInput
                name="name"
                label={t("work.portal.invite.name")}
                autoComplete="name"
                maxLength={120}
              />
              {failed}
              {submit}
            </AppForm>
          )}
        </div>
      </AuthCard>
    );
  }

  return (
    <main className="bg-muted/30 flex min-h-svh flex-col items-center p-6">
      <div className="flex w-full max-w-sm justify-end">
        <LocaleSwitch />
      </div>
      <div className="my-auto w-full max-w-sm py-8">{body}</div>
    </main>
  );
}
