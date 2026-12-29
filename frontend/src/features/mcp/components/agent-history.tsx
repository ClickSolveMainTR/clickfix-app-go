"use client";

import { useQuery } from "@tanstack/react-query";
import { useState } from "react";

import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { datetime } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";

import { argumentsLine, resultKey, resultTone } from "../lib/history";
import { mcpKeys, mcpService } from "../services/mcp.service";

const PAGE = 20;

/**
 * What the agent of one connection did (TMS-71): its tool calls, newest
 * first, as the API recorded them (arguments masked).
 */
export function AgentHistory({ slug, grant }: { slug: string; grant: string }) {
  const { t, locale } = useLocale();
  const [offset, setOffset] = useState(0);
  const history = useQuery({
    queryKey: mcpKeys.activity(slug, grant, offset),
    queryFn: () => mcpService.activity(slug, grant, PAGE, offset),
  });
  if (history.isLoading) return <Loading label={t("common.loading")} />;
  if (history.isError) {
    return (
      <ErrorState
        title={t("mcp.history.error")}
        onRetry={() => void history.refetch()}
      />
    );
  }
  const items = history.data?.items ?? [];
  const total = history.data?.total ?? 0;
  if (items.length === 0) {
    return (
      <p className="text-muted-foreground text-xs">{t("mcp.history.empty")}</p>
    );
  }
  return (
    <div className="space-y-2">
      <ul className="space-y-1.5">
        {items.map((a, i) => {
          const args = argumentsLine(a.arguments);
          return (
            <li
              key={`${a.at}-${a.tool}-${i}`}
              className="bg-muted/40 rounded-md px-2.5 py-1.5 text-xs"
            >
              <div className="flex flex-wrap items-center gap-2">
                <code className="font-mono">{a.tool}</code>
                <Badge variant={resultTone(a.result)}>
                  {t(resultKey(a.result))}
                </Badge>
                {a.code ? (
                  <span className="text-muted-foreground">{a.code}</span>
                ) : null}
                <span className="text-muted-foreground ms-auto">
                  {datetime(a.at, "dd.MM.yyyy HH:mm:ss", locale)}
                </span>
              </div>
              {args ? (
                <p className="text-muted-foreground mt-0.5 break-all">{args}</p>
              ) : null}
            </li>
          );
        })}
      </ul>
      {total > PAGE ? (
        <div className="flex items-center gap-2 text-xs">
          <Button
            size="sm"
            variant="ghost"
            disabled={offset === 0}
            onClick={() => setOffset(Math.max(0, offset - PAGE))}
          >
            {t("mcp.history.newer")}
          </Button>
          <span className="text-muted-foreground">
            {t("mcp.history.range", {
              from: offset + 1,
              to: Math.min(offset + PAGE, total),
              total,
            })}
          </span>
          <Button
            size="sm"
            variant="ghost"
            disabled={offset + PAGE >= total}
            onClick={() => setOffset(offset + PAGE)}
          >
            {t("mcp.history.older")}
          </Button>
        </div>
      ) : null}
    </div>
  );
}
