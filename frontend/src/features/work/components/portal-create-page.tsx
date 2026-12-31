"use client";

import { ArrowLeft } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";

import { EmptyState } from "@/components/common/empty-state";
import { ErrorState } from "@/components/common/error-state";
import { PageLoader } from "@/components/common/loading";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { routes } from "@/config/routes";
import { PortalComposer } from "@/features/work/components/portal-composer";
import { ItemChip } from "@/features/work/components/task-parts";
import {
  useCreatePortalRequest,
  usePortal,
  usePortalCategories,
  usePortalProjects,
} from "@/features/work/hooks/use-portal";
import { portalErrorKey } from "@/features/work/lib/portal-errors";
import { useLocale } from "@/providers/locale-provider";

const NONE = "none";

/** "Yeni talep": subject, what it is about, the message and its files. */
export function PortalCreatePage({ project }: { project: string }) {
  const { t } = useLocale();
  const { organization } = usePortal();
  const router = useRouter();
  const projects = usePortalProjects();
  const categoryQuery = usePortalCategories(project);
  const categories = categoryQuery.data ?? [];
  const create = useCreatePortalRequest(project);
  const [subject, setSubject] = useState("");
  const [category, setCategory] = useState(NONE);

  if (projects.isPending) return <PageLoader label={t("common.loading")} />;
  if (!projects.data) {
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t(portalErrorKey(projects.error))}
        onRetry={() => void projects.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  }
  // An old or mistyped address: say so before anything is written.
  const selected = projects.data.find(({ uuid }) => uuid === project);
  if (!selected || selected.archived) {
    return (
      <EmptyState
        title={t(
          selected
            ? "work.portal.errors.archived"
            : "work.portal.missing_project_title",
        )}
        description={selected ? undefined : t("work.portal.errors.not_found")}
        action={
          <Button asChild variant="outline">
            <Link href={routes.portal.home(organization, selected?.uuid)}>
              {t("work.portal.requests")}
            </Link>
          </Button>
        }
      />
    );
  }

  return (
    <div className="space-y-4">
      <Link
        href={routes.portal.home(organization, project)}
        className="text-muted-foreground hover:text-foreground inline-flex items-center gap-1.5 text-sm"
      >
        <ArrowLeft className="size-4" />
        {t("work.portal.requests")}
      </Link>
      <h1 className="text-xl font-semibold">{t("work.portal.create")}</h1>
      <section className="bg-background rounded-lg border p-4">
        <PortalComposer
          label={t("work.portal.description")}
          submitLabel="work.portal.submit"
          textRequired
          ready={Boolean(subject.trim())}
          pending={create.isPending}
          error={create.error}
          onSend={async (message) => {
            const request = await create.mutateAsync({
              ...message,
              subject: subject.trim(),
              ...(category === NONE ? {} : { category_uuid: category }),
            });
            router.replace(routes.portal.request(organization, request.uuid));
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="portal-subject">
              {t("work.requests.fields.subject")}
            </Label>
            <Input
              id="portal-subject"
              value={subject}
              maxLength={500}
              disabled={create.isPending}
              autoFocus
              onChange={(event) => setSubject(event.target.value)}
            />
          </div>
          {categoryQuery.isError && !categoryQuery.data ? (
            <div
              role="alert"
              className="text-destructive flex flex-wrap items-center gap-2 text-sm"
            >
              {t("work.portal.categories_failed")}
              <Button
                type="button"
                variant="link"
                className="h-auto p-0"
                onClick={() => void categoryQuery.refetch()}
              >
                {t("common.retry")}
              </Button>
            </div>
          ) : null}
          {categories.length ? (
            <div className="grid gap-1.5">
              <Label htmlFor="portal-category">
                {t("work.requests.fields.category")}
              </Label>
              <Select
                value={category}
                onValueChange={setCategory}
                disabled={create.isPending}
              >
                <SelectTrigger id="portal-category" className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={NONE}>
                    {t("work.requests.no_category")}
                  </SelectItem>
                  {categories.map((item) => (
                    <SelectItem key={item.uuid} value={item.uuid}>
                      <ItemChip item={item} />
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          ) : null}
        </PortalComposer>
      </section>
    </div>
  );
}
