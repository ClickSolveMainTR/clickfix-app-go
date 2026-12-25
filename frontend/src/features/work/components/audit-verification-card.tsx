"use client";

import {
  CircleAlert,
  LoaderCircle,
  RefreshCw,
  ShieldAlert,
  ShieldCheck,
} from "lucide-react";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useAuditVerification } from "@/features/work/hooks/use-audit";
import { datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

/** Whether the records are still as they were written (TMS-81). */
export function AuditVerificationCard() {
  const { t, locale } = useLocale();
  const { data, dataUpdatedAt, isError, isFetching, refetch } =
    useAuditVerification();
  // An older result is not shown for a check that runs or failed.
  const state =
    isFetching || (!data && !isError)
      ? "checking"
      : isError
        ? "failed"
        : data?.valid
          ? "valid"
          : "broken";
  const Icon = {
    checking: LoaderCircle,
    failed: CircleAlert,
    valid: ShieldCheck,
    broken: ShieldAlert,
  }[state];

  return (
    <Alert
      variant={state === "broken" ? "destructive" : "default"}
      className="mb-4"
    >
      <Icon
        className={
          state === "checking"
            ? "animate-spin"
            : state === "valid"
              ? "text-success!"
              : undefined
        }
      />
      <AlertTitle>{t(`work.audit.verify.${state}`)}</AlertTitle>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
        <span>
          {t(`work.audit.verify.${state}_description`, {
            count: data?.checked ?? 0,
            seq: data?.broken_seq ?? 0,
            time: datetime(
              new Date(dataUpdatedAt),
              "dd.MM.yyyy HH:mm:ss",
              locale,
            ),
          })}
        </span>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={isFetching}
          onClick={() => void refetch()}
        >
          <RefreshCw className="size-4" />
          {t("work.audit.verify.again")}
        </Button>
      </AlertDescription>
    </Alert>
  );
}
