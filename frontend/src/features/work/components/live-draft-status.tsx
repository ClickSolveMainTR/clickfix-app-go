"use client";

import { Button } from "@/components/ui/button";
import type { LiveState } from "@/features/work/lib/live-draft-state";
import { useLocale } from "@/providers/locale-provider";

/** The lines below the editor of a shared draft (TMS-37). */
export function LiveDraftStatus({
  state,
  failed,
  unsaved,
  pending,
  onDiscard,
}: {
  /** Null while the text is edited alone. */
  state: LiveState | null;
  failed: boolean;
  unsaved: boolean;
  pending: boolean;
  onDiscard: () => void;
}) {
  const { t } = useLocale();
  return (
    <>
      {failed ? <p>{t("work.tasks.live.alone")}</p> : null}
      {state?.denied ? (
        <p role="alert" className="text-destructive">
          {t("work.tasks.live.denied")}
        </p>
      ) : state && !state.ready ? (
        <p>{t("work.tasks.live.connecting")}</p>
      ) : state && !state.online ? (
        <p>{t("work.tasks.live.offline")}</p>
      ) : null}
      {state?.others.length ? (
        <p className="text-foreground">
          {t("work.tasks.live.others", { names: state.others.join(", ") })}
        </p>
      ) : null}
      {unsaved ? (
        <p>
          {t("work.tasks.live.unsaved")}{" "}
          <Button
            type="button"
            size="sm"
            variant="link"
            className="h-auto p-0 text-xs"
            disabled={!state?.online || pending}
            onClick={onDiscard}
          >
            {t("work.tasks.live.discard")}
          </Button>
        </p>
      ) : null}
    </>
  );
}
