"use client";

import { GitBranch, GitCommitHorizontal, GitPullRequest } from "lucide-react";

import { EntitySectionCard } from "@/components/entity";
import { Badge } from "@/components/ui/badge";
import { CardLoadError } from "@/features/work/components/task-parts";
import { useTaskGitLinks } from "@/features/work/hooks/use-tasks";
import { useLocale } from "@/providers/locale-provider";

const ICONS = {
  branch: GitBranch,
  commit: GitCommitHorizontal,
  pull_request: GitPullRequest,
} as const;

/** Short name of a link: #7, the start of a commit hash or the branch. */
function reference(kind: string, id: string) {
  if (kind === "pull_request") return `#${id}`;
  return kind === "commit" ? id.slice(0, 7) : id;
}

/** Branches, commits and pull requests that name the task's code (TMS-55). */
export function TaskGitCard({ task }: { task: string }) {
  const { t } = useLocale();
  const query = useTaskGitLinks(task);
  const items = query.data ?? [];
  if (query.isError && !query.data) {
    return <CardLoadError title={t("work.git_links.title")} query={query} />;
  }
  if (!items.length) return null;

  return (
    <EntitySectionCard title={t("work.git_links.title")} badge={items.length}>
      <ul className="divide-y">
        {items.map((link) => {
          const Icon = ICONS[link.kind];
          return (
            <li
              key={`${link.repository}:${link.kind}:${link.external_id}`}
              className="flex items-center gap-3 py-2.5"
            >
              <Icon
                className="text-muted-foreground size-4 shrink-0"
                aria-label={t(`work.git_links.kinds.${link.kind}`)}
              />
              <div className="min-w-0 flex-1">
                {link.url ? (
                  <a
                    href={link.url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="block truncate text-sm font-medium underline-offset-4 hover:underline"
                  >
                    {link.title}
                  </a>
                ) : (
                  <p className="truncate text-sm font-medium">{link.title}</p>
                )}
                <p className="text-muted-foreground truncate text-xs">
                  {link.repository} · {reference(link.kind, link.external_id)}
                </p>
              </div>
              {link.state ? (
                <Badge variant="secondary">
                  {t(`work.git_links.states.${link.state}`)}
                </Badge>
              ) : null}
            </li>
          );
        })}
      </ul>
    </EntitySectionCard>
  );
}
