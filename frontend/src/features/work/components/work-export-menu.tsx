"use client";

import { FileDown } from "lucide-react";
import { Fragment, useState } from "react";

import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useActiveOrganization } from "@/features/organizations/lib/use-active-organization";
import {
  workExportService,
  type WorkExportFormat,
  type WorkExportPath,
} from "@/features/work/services/export.service";
import { triggerBrowserDownload } from "@/lib/api/platform-form-request";
import { useLocale } from "@/providers/locale-provider";
import { appToast } from "@/providers/toast-provider";

/** The most rows the API puts in the file of a list. */
const MAX_ROWS = 10_000;

const FORMATS: { format: WorkExportFormat; label: string }[] = [
  { format: "xlsx", label: "Excel (.xlsx)" },
  { format: "csv", label: "CSV (.csv)" },
];

/**
 * Downloads what is on the screen as Excel or CSV (TMS-80). `query` holds the
 * filters of the list; with `sections` the file holds the one that is picked.
 */
export function WorkExportMenu({
  path,
  uuid,
  query,
  total = 0,
  sections,
}: {
  path: WorkExportPath;
  /** Of the project or department in the path. */
  uuid?: string;
  query?: Record<string, string | undefined>;
  total?: number;
  sections?: readonly string[];
}) {
  const { t, locale } = useLocale();
  const slug = useActiveOrganization().active?.slug ?? "";
  const [busy, setBusy] = useState(false);

  const download = async (format: WorkExportFormat, section?: string) => {
    setBusy(true);
    try {
      const { blob, filename } = await workExportService.download(
        slug,
        path,
        uuid,
        {
          ...query,
          section,
          format,
          locale,
        },
      );
      triggerBrowserDownload(blob, filename ?? `export.${format}`);
      if (total > MAX_ROWS) appToast.info(t("work.export.truncated"));
    } catch {
      appToast.error(t("work.export.failed"));
    } finally {
      setBusy(false);
    }
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="h-9"
          disabled={busy || !slug}
        >
          <FileDown className="size-4" />
          {t("work.export.menu")}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {sections
          ? FORMATS.map(({ format, label }, index) => (
              <Fragment key={format}>
                {index ? <DropdownMenuSeparator /> : null}
                <DropdownMenuLabel>{label}</DropdownMenuLabel>
                {sections.map((section) => (
                  <DropdownMenuItem
                    key={section}
                    onSelect={() => void download(format, section)}
                  >
                    {t(`work.export.section.${section}`)}
                  </DropdownMenuItem>
                ))}
              </Fragment>
            ))
          : FORMATS.map(({ format, label }) => (
              <DropdownMenuItem
                key={format}
                onSelect={() => void download(format)}
              >
                {label}
              </DropdownMenuItem>
            ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
