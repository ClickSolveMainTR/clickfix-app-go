"use client";

import { Hash, Sparkles } from "lucide-react";
import type { ReactNode } from "react";

import { Button } from "@/components/ui/button";
import { useConversationTag } from "@/features/inbox/hooks/use-inbox";
import { ItemChip } from "@/features/work/components/task-parts";
import { useProjectAI } from "@/features/work/hooks/use-estimate-suggestion";
import {
  useSuggestRequestLabels,
  useUpdateRequest,
} from "@/features/work/hooks/use-requests";
import { requestErrorKey } from "@/features/work/lib/request-errors";
import type { WorkConfigItem } from "@/features/work/types";
import { isApiError } from "@/lib/api/client";
import { useLocale } from "@/providers/locale-provider";

function Row({
  name,
  applied,
  disabled,
  onApply,
  children,
}: {
  name: string;
  applied: boolean;
  disabled: boolean;
  onApply: () => void;
  children: ReactNode;
}) {
  const { t } = useLocale();
  const action = t(
    applied ? "work.requests.suggest.applied" : "work.requests.suggest.apply",
  );
  return (
    <li className="flex items-center justify-between gap-2">
      <span className="min-w-0">{children}</span>
      <Button
        type="button"
        size="sm"
        variant="outline"
        className="shrink-0"
        aria-label={`${action}: ${name}`}
        disabled={applied || disabled}
        onClick={onApply}
      >
        {action}
      </Button>
    </li>
  );
}

/**
 * "Kategori ve etiket öner" of a request (TMS-74). Each proposal is applied by
 * its own button, like any other change. Hidden where AI may not read what
 * customers wrote.
 */
export function RequestSuggestion({
  conversation,
  project,
  category,
}: {
  conversation: { uuid: string; tags: readonly { uuid: string }[] };
  project: string;
  category: WorkConfigItem | null;
}) {
  const { t } = useLocale();
  const ai = useProjectAI(project);
  const suggest = useSuggestRequestLabels(conversation.uuid);
  const update = useUpdateRequest(conversation.uuid);
  const tagging = useConversationTag(conversation.uuid);
  if (!ai.data?.available || !ai.data.customer_data) return null;

  const { data, error } = suggest;
  const errorKey = isApiError(error) ? requestErrorKey(error) : null;
  const proposed = data?.category;
  return (
    <div className="space-y-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={suggest.isPending}
        onClick={() => suggest.mutate()}
      >
        <Sparkles className="size-4" />
        {t(
          suggest.isPending
            ? "work.requests.suggest.loading"
            : "work.requests.suggest.action",
        )}
      </Button>
      <div aria-live="polite">
        {data?.reason ? (
          <p className="text-muted-foreground text-xs">
            {t(`work.requests.suggest.${data.reason}`)}
          </p>
        ) : data ? (
          <div className="space-y-3 rounded-md border p-3">
            {proposed ? (
              <div className="space-y-1">
                <p className="text-muted-foreground text-xs">
                  {t("work.requests.fields.category")}
                </p>
                <ul>
                  <Row
                    name={proposed.name}
                    applied={category?.uuid === proposed.uuid}
                    disabled={update.isPending}
                    onApply={() =>
                      update.mutate({ category_uuid: proposed.uuid })
                    }
                  >
                    <ItemChip item={proposed} />
                  </Row>
                </ul>
                {category && category.uuid !== proposed.uuid ? (
                  <p className="text-muted-foreground text-xs">
                    {t("work.requests.suggest.replaces", {
                      name: category.name,
                    })}
                  </p>
                ) : null}
              </div>
            ) : null}
            {data.tags.length > 0 ? (
              <div className="space-y-1">
                <p className="text-muted-foreground text-xs">
                  {t("inbox.context.tags")}
                </p>
                <ul className="space-y-1">
                  {data.tags.map((tag) => (
                    <Row
                      key={tag.uuid}
                      name={tag.name}
                      applied={conversation.tags.some(
                        ({ uuid }) => uuid === tag.uuid,
                      )}
                      disabled={tagging.add.isPending}
                      onApply={() => tagging.add.mutate({ uuid: tag.uuid })}
                    >
                      <span className="flex min-w-0 items-center gap-1 text-sm">
                        <Hash className="text-muted-foreground size-3 shrink-0" />
                        <span className="truncate">{tag.name}</span>
                      </span>
                    </Row>
                  ))}
                </ul>
              </div>
            ) : null}
          </div>
        ) : error ? (
          <p className="text-destructive text-xs">
            {errorKey ? t(errorKey) : error.message}
          </p>
        ) : null}
      </div>
    </div>
  );
}
