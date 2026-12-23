"use client";

import { useMemo, useState } from "react";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { CircleX, KeyRound, LogIn } from "lucide-react";
import { z } from "zod";

import { AppForm, AppInput } from "@/components/forms";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { FieldGroup } from "@/components/ui/field";
import { routes } from "@/config/routes";
import { safeNextPath } from "@/lib/auth/next-path";
import {
  discoverOrganizationSSO,
  startOrganizationSSO,
} from "@/lib/auth/organization-sso";
import { useAuth } from "@/providers/auth-provider";
import { useLocale } from "@/providers/locale-provider";

import { AuthCard } from "./auth-card";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** `?sso=` outcomes the BFF callback sends back here (static keys). */
const OUTCOME_KEYS: Record<string, string> = {
  failed: "auth.sso.outcome_failed",
  mismatch: "auth.sso.outcome_mismatch",
  session: "auth.sso.outcome_session",
};

/**
 * Organization SSO sign-in (CF-128, TMS-3). Without an organization in the
 * link the visitor's e-mail domain finds it. A signed-in user verifies the
 * session; a signed-out one is signed in when the API allows it for the
 * account, otherwise (`?sso=session`) they sign in themselves and come back.
 */
export function OrganizationSSOSignIn() {
  const { t } = useLocale();
  const params = useSearchParams();
  const { bootstrapped, isAuthenticated, user } = useAuth();
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const organization = params.get("organization") ?? "";
  const next = safeNextPath(params.get("next"), routes.cms.home);
  const outcome = OUTCOME_KEYS[params.get("sso") ?? ""];
  const membership = user?.organizations.find(
    (o) => o.uuid.toLowerCase() === organization.toLowerCase(),
  );
  const self = `${routes.guest.loginSSO}?${new URLSearchParams({
    organization,
    next,
  }).toString()}`;

  const emailSchema = useMemo(
    () =>
      z.object({
        email: z.string().trim().email(t("auth.validation.email")),
      }),
    [t],
  );

  const start = async (target: string) => {
    setPending(true);
    setError(null);
    try {
      window.location.assign(await startOrganizationSSO(target, next));
    } catch {
      setError("auth.sso.start_failed");
      setPending(false);
    }
  };

  const discover = async (email: string) => {
    setPending(true);
    setError(null);
    try {
      const found = await discoverOrganizationSSO(email);
      if (found) return await start(found);
      setError("auth.sso.not_found");
    } catch {
      setError("auth.sso.discover_failed");
    }
    setPending(false);
  };

  const message = error ?? outcome;
  const alert = message ? (
    <Alert variant="destructive">
      <CircleX className="size-4" />
      <AlertDescription>{t(message)}</AlertDescription>
    </Alert>
  ) : null;

  if (!UUID.test(organization)) {
    return (
      <AuthCard
        title={t("auth.sso.title")}
        description={t("auth.sso.email_description")}
      >
        <AppForm
          schema={emailSchema}
          defaultValues={{ email: "" }}
          onSubmit={({ email }) => discover(email)}
        >
          <FieldGroup>
            {alert}
            <AppInput
              name="email"
              label={t("auth.sso.email")}
              type="email"
              autoComplete="email"
              placeholder={t("auth.placeholders.email")}
            />
            <Button type="submit" className="w-full" disabled={pending}>
              <KeyRound className="size-4" />
              {pending ? t("auth.sso.redirecting") : t("auth.sso.continue")}
            </Button>
            <Button asChild variant="ghost" className="w-full">
              <Link href={routes.guest.login}>{t("auth.back_to_login")}</Link>
            </Button>
          </FieldGroup>
        </AppForm>
      </AuthCard>
    );
  }

  return (
    <AuthCard
      title={
        membership
          ? t("auth.sso.title_org", { name: membership.name })
          : t("auth.sso.title")
      }
      description={t(
        isAuthenticated
          ? "auth.sso.description"
          : "auth.sso.description_signed_out",
      )}
    >
      <div className="space-y-4">
        {alert}
        {!bootstrapped ? (
          <p className="text-muted-foreground text-center text-sm">
            {t("common.loading")}
          </p>
        ) : (
          <>
            {user?.email ? (
              <p className="text-muted-foreground text-center text-sm">
                {t("auth.sso.signed_in_as", { email: user.email })}
              </p>
            ) : null}
            <Button
              type="button"
              className="w-full"
              disabled={pending}
              onClick={() => void start(organization)}
            >
              <KeyRound className="size-4" />
              {pending ? t("auth.sso.redirecting") : t("auth.sso.continue")}
            </Button>
            <Button asChild variant="ghost" className="w-full">
              {isAuthenticated ? (
                <Link href={routes.cms.home}>{t("auth.sso.cancel")}</Link>
              ) : (
                <Link
                  href={`${routes.guest.login}?${new URLSearchParams({ next: self }).toString()}`}
                >
                  <LogIn className="size-4" />
                  {t("auth.sso.sign_in_first")}
                </Link>
              )}
            </Button>
          </>
        )}
      </div>
    </AuthCard>
  );
}
