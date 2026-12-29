"use client";

import { LogOut } from "lucide-react";
import Link from "next/link";
import { useMemo, useState, type ReactNode } from "react";

import { ErrorState } from "@/components/common/error-state";
import { PageLoader } from "@/components/common/loading";
import { LocaleSwitch } from "@/components/layout/locale-switch";
import { MarkdownContent } from "@/components/markdown/markdown-content";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { routes } from "@/config/routes";
import { AuthCard } from "@/features/auth/components/auth-card";
import { PortalSignIn } from "@/features/work/components/portal-sign-in";
import {
  PortalContext,
  usePortal,
  usePortalMe,
  usePortalNotice,
  usePortalSignOut,
  useReadPortalNotice,
} from "@/features/work/hooks/use-portal";
import { portalErrorKey } from "@/features/work/lib/portal-errors";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** A page without a customer: sign-in, a wrong address, an outage. */
function Outside({ children }: { children: ReactNode }) {
  return (
    <main className="bg-muted/30 flex min-h-svh flex-col items-center p-6">
      <div className="flex w-full max-w-sm justify-end">
        <LocaleSwitch />
      </div>
      <div className="my-auto w-full max-w-sm py-8">{children}</div>
    </main>
  );
}

/**
 * The privacy notice for customers. Until they confirm that they read it, it
 * cannot be closed, only left (as in the panel, TMS-82); later it opens from
 * the footer.
 */
function PortalNotice({ onLeave }: { onLeave: () => void }) {
  const { t } = useLocale();
  const own = usePortalNotice().data;
  const read = useReadPortalNotice();
  const [open, setOpen] = useState(false);
  if (!own?.notice) return null;
  const { uuid, title, body } = own.notice;
  const must = own.must_read;

  return (
    <>
      <Button
        type="button"
        variant="link"
        className="text-muted-foreground h-auto p-0 text-xs"
        onClick={() => setOpen(true)}
      >
        {title}
      </Button>
      <Dialog open={must || open} onOpenChange={setOpen}>
        <DialogContent hideClose={must} className="max-w-2xl">
          <DialogHeader>
            <DialogTitle>{title}</DialogTitle>
            <DialogDescription>
              {t(must ? "work.portal.notice_hint" : "work.portal.notice_read")}
            </DialogDescription>
          </DialogHeader>
          <MarkdownContent markdown={body} className="min-w-0 text-sm" />
          {must ? (
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onLeave}>
                {t("work.portal.sign_out")}
              </Button>
              <Button
                type="button"
                disabled={read.isPending}
                onClick={() =>
                  read.mutate(uuid, {
                    onError: (error) =>
                      appToast.error(
                        t(
                          isApiError(error) &&
                            error.code === "PRIVACY_NOTICE_SUPERSEDED"
                            ? "work.privacy.superseded"
                            : "work.privacy.read_failed",
                        ),
                      ),
                  })
                }
              >
                {t("work.privacy.confirm_read")}
              </Button>
            </DialogFooter>
          ) : null}
        </DialogContent>
      </Dialog>
    </>
  );
}

function Inside({ children }: { children: ReactNode }) {
  const { t } = useLocale();
  const { organization, me } = usePortal();
  const signOut = usePortalSignOut();
  const leave = () =>
    signOut.mutate(undefined, {
      onError: (error) => appToast.error(t(portalErrorKey(error))),
    });

  return (
    <div className="bg-muted/30 flex min-h-svh flex-col">
      <header className="bg-background border-b">
        <div className="mx-auto flex max-w-3xl items-center gap-3 px-4 py-3">
          <Link
            href={routes.portal.home(organization)}
            className="min-w-0 flex-1 rounded-md"
          >
            <span className="font-display block truncate font-semibold">
              {me.organization.name}
            </span>
            <span className="text-muted-foreground block truncate text-xs">
              {t("work.portal.title")}
            </span>
          </Link>
          <span
            className="text-muted-foreground hidden max-w-48 truncate text-sm sm:block"
            title={me.email}
          >
            {me.name}
          </span>
          <LocaleSwitch />
          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="rounded-full"
            aria-label={t("work.portal.sign_out")}
            title={t("work.portal.sign_out")}
            disabled={signOut.isPending}
            onClick={leave}
          >
            <LogOut className="size-4" />
          </Button>
        </div>
      </header>
      <main className="mx-auto w-full max-w-3xl flex-1 px-4 py-6">
        {children}
      </main>
      <footer className="mx-auto w-full max-w-3xl px-4 pb-6">
        <PortalNotice onLeave={leave} />
      </footer>
    </div>
  );
}

/**
 * `/portal/{organization}`: the customer's own site, apart from the panel
 * (TMS-47). Shows the sign-in while nobody is signed in, at any address, so
 * that a link to a request works after signing in.
 */
export function PortalFrame({
  organization,
  children,
}: {
  organization: string;
  children: ReactNode;
}) {
  const { t } = useLocale();
  const query = usePortalMe(organization);
  const error = isApiError(query.error) ? query.error : null;
  const me = query.data;
  const value = useMemo(
    () => (me ? { organization, me } : null),
    [me, organization],
  );

  if (error?.isUnauthorized) {
    return (
      <Outside>
        <PortalSignIn organization={organization} />
      </Outside>
    );
  }
  if (value) {
    return (
      <PortalContext.Provider value={value}>
        <Inside>{children}</Inside>
      </PortalContext.Provider>
    );
  }
  if (query.isPending) return <PageLoader label={t("common.loading")} />;
  return (
    <Outside>
      {error?.isNotFound ? (
        <AuthCard title={t("work.portal.unknown_title")}>
          <p className="text-muted-foreground text-center text-sm">
            {t("work.portal.unknown_body")}
          </p>
        </AuthCard>
      ) : (
        <ErrorState
          title={t("common.error_generic")}
          description={t(portalErrorKey(error))}
          onRetry={() => void query.refetch()}
          retryLabel={t("common.retry")}
        />
      )}
    </Outside>
  );
}
