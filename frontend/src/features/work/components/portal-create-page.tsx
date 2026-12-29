"use client";

import { ArrowLeft } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";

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
} from "@/features/work/hooks/use-portal";
import { useLocale } from "@/providers/locale-provider";

const NONE = "none";

/** "Yeni talep": subject, what it is about, the message and its files. */
export function PortalCreatePage({ project }: { project: string }) {
  const { t } = useLocale();
  const { organization } = usePortal();
  const router = useRouter();
  const categories = usePortalCategories(project).data ?? [];
  const create = useCreatePortalRequest(project);
  const [subject, setSubject] = useState("");
  const [category, setCategory] = useState(NONE);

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
