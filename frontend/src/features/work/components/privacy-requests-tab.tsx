"use client";

import type { ColumnDef } from "@tanstack/react-table";
import { format } from "date-fns";
import { Archive, Download, UserX } from "lucide-react";
import { useMemo, useRef, useState } from "react";

import { StatusChip } from "@/components/common/status-chip";
import {
  EntitySectionCard,
  EntityTable,
  useServerListState,
} from "@/components/entity";
import { createColumn } from "@/components/tables";
import { AsyncCombobox } from "@/components/ui/async-combobox";
import { Button } from "@/components/ui/button";
import { DatePicker } from "@/components/ui/date-picker";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { ErasureConfirmDialog } from "@/features/compliance/erasure-confirm-dialog";
import {
  useCreateSubjectRequest,
  useDownloadSubjectRequest,
  useSearchPrivacySubjects,
  useSubjectRequests,
} from "@/features/work/hooks/use-privacy";
import type {
  WorkPrivacySubject,
  WorkSubjectRequest,
} from "@/features/work/types";
import { date, datetime } from "@/lib/utils/format";
import { useLocale } from "@/providers/locale-provider";

type Kind = WorkSubjectRequest["kind"];

const STATUS_TONE = {
  pending: "default",
  processing: "warning",
  completed: "success",
  cancelled: "danger",
} as const;

const today = () => format(new Date(), "yyyy-MM-dd");

function NewRequestCard() {
  const { t } = useLocale();
  const search = useSearchPrivacySubjects();
  const create = useCreateSubjectRequest();
  const found = useRef(new Map<string, WorkPrivacySubject>());
  const [person, setPerson] = useState<WorkPrivacySubject | null>(null);
  const [kind, setKind] = useState<Kind>("export");
  const [receivedOn, setReceivedOn] = useState(today);
  const [erasing, setErasing] = useState(false);

  const erase = kind === "erase";
  const future = receivedOn > today();
  const blocked = erase && person?.member === true;
  const submit = (done?: () => void) => {
    if (!person) return;
    create.mutate(
      { user_uuid: person.uuid, kind, received_on: receivedOn },
      {
        onSuccess: () => {
          done?.();
          setPerson(null);
          setKind("export");
          setReceivedOn(today());
        },
      },
    );
  };

  return (
    <EntitySectionCard
      title={t("work.privacy.requests.new_title")}
      description={t("work.privacy.requests.new_description")}
    >
      <div className="space-y-4">
        <div className="grid gap-4 md:grid-cols-3">
          <div className="space-y-2">
            <Label>{t("work.privacy.requests.person")}</Label>
            <AsyncCombobox
              value={person?.uuid ?? ""}
              initialOptions={
                person ? [{ value: person.uuid, label: person.name }] : []
              }
              loadOptions={async (q) => {
                const items = await search(q);
                for (const item of items) found.current.set(item.uuid, item);
                return items.map((item) => ({
                  value: item.uuid,
                  label: item.name || item.email,
                  description: item.member
                    ? item.email
                    : `${item.email} · ${t("work.privacy.requests.former")}`,
                }));
              }}
              onValueChange={(uuid) =>
                setPerson(found.current.get(uuid) ?? null)
              }
              placeholder={t("work.privacy.requests.person_placeholder")}
              searchPlaceholder={t("work.privacy.requests.person_search")}
              emptyText={t("work.privacy.requests.person_empty")}
              className="w-full"
              clearable
            />
            <p className="text-muted-foreground text-xs">
              {t("work.privacy.requests.person_hint")}
            </p>
          </div>
          <div className="space-y-2">
            <Label htmlFor="subject-request-kind">
              {t("privacy.columns.kind")}
            </Label>
            <Select value={kind} onValueChange={(v) => setKind(v as Kind)}>
              <SelectTrigger id="subject-request-kind" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="export">
                  {t("privacy.kind.export")}
                </SelectItem>
                <SelectItem value="erase">{t("privacy.kind.erase")}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="space-y-2">
            <Label htmlFor="subject-request-received">
              {t("work.privacy.requests.received_on")}
            </Label>
            <DatePicker
              id="subject-request-received"
              value={receivedOn}
              onChange={setReceivedOn}
              aria-invalid={future}
              className="w-full"
            />
            {future ? (
              <p className="text-destructive text-xs">
                {t("work.privacy.requests.received_future")}
              </p>
            ) : null}
          </div>
        </div>
        <p
          className={
            blocked
              ? "text-destructive text-sm"
              : "text-muted-foreground text-sm"
          }
        >
          {t(
            blocked
              ? "work.privacy.requests.erase_member"
              : `work.privacy.requests.${kind}_hint`,
          )}
        </p>
        <Button
          type="button"
          variant={erase ? "destructive" : "default"}
          disabled={
            !person || !receivedOn || future || blocked || create.isPending
          }
          onClick={() => (erase ? setErasing(true) : submit())}
        >
          {erase ? (
            <UserX className="size-4" />
          ) : (
            <Archive className="size-4" />
          )}
          {t(`privacy.new_request.${kind}`)}
        </Button>
      </div>
      {person ? (
        <ErasureConfirmDialog
          name={person.name || person.email}
          scope={
            <>
              <p>{t("work.privacy.requests.erase_scope")}</p>
              <p className="mt-2">
                {t(
                  person.account_will_close
                    ? "work.privacy.requests.erase_account_closes"
                    : "work.privacy.requests.erase_account_stays",
                )}
              </p>
            </>
          }
          pending={create.isPending}
          open={erasing}
          onOpenChange={setErasing}
          onConfirm={submit}
        />
      ) : null}
    </EntitySectionCard>
  );
}

/** Data subject requests of employees: record one, and the log (TMS-84). */
export function PrivacyRequestsTab() {
  const { t, locale } = useLocale();
  const listState = useServerListState({
    initialSort: "",
    initialPageSize: 20,
  });
  const { limit, offset } = listState.params;
  const query = useSubjectRequests({ limit, offset });
  const {
    mutate: download,
    isPending,
    variables,
  } = useDownloadSubjectRequest();

  const columns = useMemo(
    () =>
      [
        createColumn<WorkSubjectRequest>({
          id: "person",
          accessorFn: (row) => row.subject.name,
          labelKey: "work.privacy.requests.person",
          enableSorting: false,
          gridPrimary: true,
          cell: ({ row: { original } }) => (
            <div className="min-w-0">
              <p className="truncate font-medium">
                {original.subject.name || t("work.privacy.deleted_person")}
              </p>
              <p className="text-muted-foreground truncate text-xs">
                {original.subject.email}
              </p>
            </div>
          ),
        }),
        createColumn<WorkSubjectRequest>({
          accessorKey: "kind",
          labelKey: "privacy.columns.kind",
          enableSorting: false,
          cell: ({ row }) => t(`privacy.kind.${row.original.kind}`),
        }),
        createColumn<WorkSubjectRequest>({
          accessorKey: "received_on",
          labelKey: "work.privacy.requests.received_on",
          enableSorting: false,
          cell: ({ row }) => date(row.original.received_on, undefined, locale),
        }),
        createColumn<WorkSubjectRequest>({
          accessorKey: "due_on",
          labelKey: "work.privacy.requests.due_on",
          enableSorting: false,
          cell: ({ row: { original } }) => (
            <div className="flex items-center gap-2">
              {date(original.due_on, undefined, locale)}
              {!original.completed_at && original.due_on < today() ? (
                <StatusChip
                  label={t("work.privacy.requests.overdue")}
                  tone="danger"
                />
              ) : null}
            </div>
          ),
        }),
        createColumn<WorkSubjectRequest>({
          accessorKey: "status",
          labelKey: "privacy.columns.status",
          enableSorting: false,
          cell: ({ row: { original } }) => (
            <StatusChip
              label={t(
                original.status === "cancelled"
                  ? "work.privacy.requests.cancelled"
                  : `privacy.status.${original.status}`,
              )}
              tone={STATUS_TONE[original.status]}
            />
          ),
        }),
        createColumn<WorkSubjectRequest>({
          accessorKey: "requested_by",
          labelKey: "privacy.columns.requested_by",
          enableSorting: false,
        }),
        createColumn<WorkSubjectRequest>({
          id: "download",
          labelKey: "privacy.columns.download",
          enableSorting: false,
          cell: ({ row: { original } }) => {
            if (original.kind !== "export" || original.status !== "completed") {
              return null;
            }
            if (!original.downloadable) {
              return (
                <span className="text-muted-foreground text-xs">
                  {t("privacy.download_expired")}
                </span>
              );
            }
            return (
              <div className="flex flex-col items-start gap-0.5">
                <Button
                  size="sm"
                  variant="outline"
                  disabled={isPending && variables === original.uuid}
                  onClick={() => download(original.uuid)}
                >
                  <Download className="size-4" />
                  {t("privacy.download")}
                </Button>
                {original.expires_at ? (
                  <span className="text-muted-foreground text-xs">
                    {t("privacy.download_until", {
                      date: datetime(original.expires_at, undefined, locale),
                    })}
                  </span>
                ) : null}
              </div>
            );
          },
        }),
      ] as ColumnDef<WorkSubjectRequest, unknown>[],
    [download, isPending, locale, t, variables],
  );

  return (
    <div className="space-y-6">
      <NewRequestCard />
      <EntitySectionCard
        title={t("work.privacy.requests.log_title")}
        description={t("work.privacy.requests.log_description")}
      >
        <EntityTable
          columns={columns}
          data={query.data?.items ?? []}
          getRowId={(row) => row.uuid}
          isLoading={query.isLoading}
          isError={query.isError}
          errorDescription={t("work.privacy.requests.load_failed")}
          onRetry={() => void query.refetch()}
          emptyTitle={t("work.privacy.requests.empty_title")}
          emptyDescription={t("work.privacy.requests.empty_description")}
          total={query.data?.total ?? 0}
          state={listState.tableState}
          features={{
            globalFilter: false,
            viewMode: false,
            columnFilters: false,
            rowSelection: false,
          }}
        />
      </EntitySectionCard>
    </div>
  );
}
