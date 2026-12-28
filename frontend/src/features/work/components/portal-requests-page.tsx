"use client";

import { Plus } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";

import { EmptyState } from "@/components/common/empty-state";
import { ErrorState } from "@/components/common/error-state";
import { PageLoader } from "@/components/common/loading";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { routes } from "@/config/routes";
import { ItemChip } from "@/features/work/components/task-parts";
import {
  usePortal,
  usePortalProjects,
  usePortalRequests,
} from "@/features/work/hooks/use-portal";
import { portalErrorKey } from "@/features/work/lib/portal-errors";
import type {
  WorkPortalProject,
  WorkPortalRequest,
} from "@/features/work/types";
import { date } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

function RequestRow({ request }: { request: WorkPortalRequest }) {
  const { t, locale } = useLocale();
  const { organization } = usePortal();
  return (
    <li>
      <Link
        href={routes.portal.request(organization, request.uuid)}
        className="hover:bg-muted/50 focus-visible:ring-ring flex flex-col gap-1.5 px-4 py-3 outline-none focus-visible:ring-2 focus-visible:ring-inset sm:flex-row sm:items-center sm:gap-4"
      >
        <span className="min-w-0 flex-1">
          <span className="block font-medium break-words">
            {request.subject || t("work.requests.no_subject")}
          </span>
          <span className="text-muted-foreground block text-xs">
            #{request.number}
            {` · ${date(request.created_at, undefined, locale)}`}
            {request.category ? ` · ${request.category.name}` : ""}
            {request.own ? "" : ` · ${request.contact_name}`}
          </span>
        </span>
        <ItemChip item={request.status} />
      </Link>
    </li>
  );
}

function RequestList({ project }: { project: WorkPortalProject }) {
  const { t } = useLocale();
  const query = usePortalRequests(project.uuid);
  if (query.isPending) return <PageLoader label={t("common.loading")} />;
  if (!query.data) {
    return (
      <ErrorState
        title={t("work.requests.load_failed")}
        description={t(portalErrorKey(query.error))}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  // A request opened meanwhile moves the pages: each one is shown once.
  const requests = [
    ...new Map(
      query.data.pages.flatMap(({ items }) =>
        items.map((item) => [item.uuid, item] as const),
      ),
    ).values(),
  ];
  if (!requests.length) {
    return (
      <EmptyState
        title={t("work.portal.empty_title")}
        description={project.archived ? undefined : t("work.portal.empty_body")}
      />
    );
  }
  return (
    <div className="space-y-4">
      <ul className="bg-background divide-y overflow-hidden rounded-lg border">
        {requests.map((request) => (
          <RequestRow key={request.uuid} request={request} />
        ))}
      </ul>
      {query.hasNextPage ? (
        <Button
          type="button"
          variant="outline"
          className="w-full"
          disabled={query.isFetchingNextPage}
          onClick={() => void query.fetchNextPage()}
        >
          {t("work.portal.more")}
        </Button>
      ) : null}
    </div>
  );
}

/** The customer's requests, one project at a time. */
export function PortalRequestsPage({ project }: { project?: string }) {
  const { t } = useLocale();
  const { organization } = usePortal();
  const router = useRouter();
  const query = usePortalProjects();
  if (query.isPending) return <PageLoader label={t("common.loading")} />;
  if (!query.data) {
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t(portalErrorKey(query.error))}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  const projects = query.data;
  const selected = projects.find(({ uuid }) => uuid === project) ?? projects[0];
  if (!selected) {
    return (
      <EmptyState
        title={t("work.portal.no_project_title")}
        description={t("work.portal.no_project_body")}
      />
    );
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="flex-1 text-xl font-semibold">
          {t("work.portal.requests")}
        </h1>
        {selected.archived ? null : (
          <Button asChild>
            <Link href={routes.portal.create(organization, selected.uuid)}>
              <Plus className="size-4" />
              {t("work.portal.create")}
            </Link>
          </Button>
        )}
      </div>
      {projects.length > 1 ? (
        <Select
          value={selected.uuid}
          onValueChange={(uuid) =>
            router.replace(routes.portal.home(organization, uuid))
          }
        >
          <SelectTrigger
            className="bg-background w-full sm:w-72"
            aria-label={t("work.portal.project")}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {projects.map(({ uuid, name }) => (
              <SelectItem key={uuid} value={uuid}>
                {name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      ) : (
        <p className="text-muted-foreground text-sm">{selected.name}</p>
      )}
      {selected.archived ? (
        <p className="text-muted-foreground text-sm">
          {t("work.portal.errors.archived")}
        </p>
      ) : null}
      <RequestList key={selected.uuid} project={selected} />
    </div>
  );
}
