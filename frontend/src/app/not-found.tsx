"use client";

import Link from "next/link";

import { EmptyState } from "@/components/common/empty-state";
import { Button } from "@/components/ui/button";
import { useLocale } from "@/providers/locale-provider";

/** Translated 404 for unknown URLs and `notFound()` calls. */
export default function NotFound() {
  const { t } = useLocale();

  return (
    <main className="flex min-h-[70vh] items-center justify-center p-6">
      <EmptyState
        title={t("common.not_found_title")}
        description={t("common.not_found_description")}
        action={
          <Button asChild>
            <Link href="/">{t("common.go_home")}</Link>
          </Button>
        }
      />
    </main>
  );
}
