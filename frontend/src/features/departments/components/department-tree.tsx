"use client";

import {
  DndContext,
  DragOverlay,
  PointerSensor,
  pointerWithin,
  useDraggable,
  useDroppable,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import {
  ChevronRight,
  ExternalLink,
  FolderInput,
  GripVertical,
  Plus,
  Trash2,
  Users,
} from "lucide-react";
import { useRouter } from "next/navigation";
import { useMemo, useState, type ReactNode } from "react";

import { EmptyState } from "@/components/common/empty-state";
import { ErrorState } from "@/components/common/error-state";
import { Loading } from "@/components/common/loading";
import { DeleteDialog } from "@/components/dialogs/delete-dialog";
import {
  EntityDrawer,
  EntityRowActions,
  type EntityRowAction,
} from "@/components/entity";
import { Button } from "@/components/ui/button";
import { permissions } from "@/config/permissions";
import { routes } from "@/config/routes";
import {
  AddTeamDialog,
  type AddTeamTarget,
} from "@/features/departments/components/add-team-dialog";
import { DepartmentMembersTab } from "@/features/departments/components/department-members-tab";
import {
  MoveTeamDialog,
  type MoveTeamTarget,
} from "@/features/departments/components/move-team-dialog";
import { useDepartmentTree } from "@/features/departments/hooks/use-departments";
import {
  buildDepartmentTree,
  departmentPlace,
  moveOptions,
  teamPlace,
  type DepartmentNode,
  type Place,
  type TeamNode,
} from "@/features/departments/lib/tree";
import type { TreeTeam } from "@/features/departments/types";
import { TeamMembersTab } from "@/features/teams/components/team-members-tab";
import { TeamColorDot } from "@/features/teams/components/teams-columns";
import { useDeleteTeam, useTeam } from "@/features/teams/hooks/use-teams";
import { cn } from "@/lib/utils";
import { useLocale } from "@/providers/locale-provider";
import { usePermission } from "@/providers/permission-provider";

/**
 * Drag handle for the pointer. Keyboard and screen reader users move a team
 * with the "Taşı" action, so it stays out of the tab order.
 */
function DragHandle({ team }: { team: TreeTeam }) {
  const { t } = useLocale();
  const { setNodeRef, listeners } = useDraggable({
    id: team.uuid,
    data: { team },
  });
  return (
    <span
      ref={setNodeRef}
      {...listeners}
      aria-hidden
      title={t("departments.tree.drag")}
      className="text-muted-foreground shrink-0 cursor-grab touch-none"
    >
      <GripVertical className="size-4" />
    </span>
  );
}

function TreeRow({
  place,
  depth,
  name,
  color,
  memberCount,
  droppable,
  expanded,
  onToggle,
  handle,
  actions,
}: {
  place: Place;
  depth: number;
  name: string;
  color?: string;
  memberCount?: number;
  /** The dragged team can be dropped here. */
  droppable: boolean;
  /** Undefined: nothing below. */
  expanded?: boolean;
  onToggle: () => void;
  handle?: ReactNode;
  actions: EntityRowAction[];
}) {
  const { t } = useLocale();
  const { setNodeRef, isOver } = useDroppable({
    id: place,
    disabled: !droppable,
  });
  return (
    <div
      ref={setNodeRef}
      className={cn(
        "hover:bg-muted/50 flex flex-wrap items-center gap-2 rounded-md px-2 py-1.5",
        isOver && droppable && "bg-accent ring-ring ring-2",
      )}
      style={{ paddingInlineStart: `${depth * 1.5 + 0.5}rem` }}
    >
      {handle}
      {expanded === undefined ? (
        <span className="size-8 shrink-0" />
      ) : (
        <Button
          type="button"
          size="icon-sm"
          variant="ghost"
          aria-expanded={expanded}
          aria-label={t(
            expanded ? "departments.tree.collapse" : "departments.tree.expand",
            { name },
          )}
          onClick={onToggle}
        >
          <ChevronRight
            className={cn("transition-transform", expanded && "rotate-90")}
          />
        </Button>
      )}
      {color === undefined ? null : <TeamColorDot color={color} />}
      <span
        className={cn("min-w-0 truncate", depth === 0 && "font-medium")}
        title={name}
      >
        {name}
      </span>
      {memberCount === undefined ? null : (
        <span className="text-muted-foreground shrink-0 text-xs tabular-nums">
          {t("departments.tree.member_count", { count: memberCount })}
        </span>
      )}
      <div className="ms-auto">
        <EntityRowActions actions={actions} label={name} />
      </div>
    </div>
  );
}

type MembersTarget = {
  kind: "department" | "team";
  uuid: string;
  name: string;
};

function TeamMembers({ uuid }: { uuid: string }) {
  const { t } = useLocale();
  const query = useTeam(uuid);
  if (query.data) return <TeamMembersTab team={query.data} />;
  if (query.isError)
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t("teams.not_found")}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  return <Loading label={t("common.loading")} />;
}

/**
 * Departments with their nested teams (TMS-6): add, move and delete teams and
 * manage direct members. A drop only opens the move dialog with the place
 * filled in, so a slip of the mouse changes nothing.
 */
export function DepartmentTreeView() {
  const { t } = useLocale();
  const { can } = usePermission();
  const router = useRouter();
  const query = useDepartmentTree();
  const remove = useDeleteTeam();
  const canWrite = can(permissions.tenant.teams.write);
  const [collapsed, setCollapsed] = useState<ReadonlySet<Place>>(new Set());
  const [dragged, setDragged] = useState<TreeTeam | null>(null);
  const [adding, setAdding] = useState<AddTeamTarget | null>(null);
  const [moving, setMoving] = useState<MoveTeamTarget | null>(null);
  const [deleting, setDeleting] = useState<TreeTeam | null>(null);
  const [members, setMembers] = useState<MembersTarget | null>(null);
  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 8 } }),
  );

  const tree = query.data;
  const nodes = useMemo(() => (tree ? buildDepartmentTree(tree) : []), [tree]);
  const dropPlaces = useMemo(
    () =>
      new Set(
        tree && dragged ? moveOptions(tree, dragged).map((o) => o.place) : [],
      ),
    [tree, dragged],
  );

  if (query.isLoading) return <Loading label={t("common.loading")} />;
  if (!tree)
    return (
      <ErrorState
        title={t("common.error_generic")}
        description={t("departments.tree.load_failed")}
        onRetry={() => void query.refetch()}
        retryLabel={t("common.retry")}
      />
    );
  if (!tree.departments.length && !tree.teams.length)
    return (
      <EmptyState
        title={t("departments.empty_title")}
        description={t("departments.empty_description")}
      />
    );

  const toggle = (place: Place) =>
    setCollapsed((previous) => {
      const next = new Set(previous);
      if (!next.delete(place)) next.add(place);
      return next;
    });

  const teamRow = (team: TeamNode, depth: number) => {
    const place = teamPlace(team.uuid);
    const expanded = team.children.length ? !collapsed.has(place) : undefined;
    const actions: EntityRowAction[] = [
      {
        id: "add",
        label: t("departments.tree.add_sub_team"),
        icon: Plus,
        permission: permissions.tenant.teams.write,
        onSelect: () => setAdding({ place, name: team.name }),
      },
      {
        id: "move",
        label: t("departments.tree.move"),
        icon: FolderInput,
        permission: permissions.tenant.teams.write,
        onSelect: () => setMoving({ team }),
      },
      {
        id: "members",
        label: t("departments.tree.members"),
        icon: Users,
        onSelect: () =>
          setMembers({ kind: "team", uuid: team.uuid, name: team.name }),
      },
      {
        id: "open",
        label: t("departments.tree.open"),
        icon: ExternalLink,
        onSelect: () => router.push(routes.cms.teams.detail(team.uuid)),
      },
      {
        id: "delete",
        label: t("teams.actions.delete"),
        icon: Trash2,
        permission: permissions.tenant.teams.write,
        variant: "destructive",
        onSelect: () => setDeleting(team),
      },
    ];
    return (
      <li key={team.uuid}>
        <TreeRow
          place={place}
          depth={depth}
          name={team.name}
          color={team.color}
          memberCount={team.member_count}
          droppable={dropPlaces.has(place)}
          expanded={expanded}
          onToggle={() => toggle(place)}
          handle={canWrite ? <DragHandle team={team} /> : null}
          actions={actions}
        />
        {expanded ? (
          <ul>{team.children.map((child) => teamRow(child, depth + 1))}</ul>
        ) : null}
      </li>
    );
  };

  const departmentRow = ({ department, teams }: DepartmentNode) => {
    // An empty "no department" group is only useful as a place to move to.
    if (!department && !teams.length && !canWrite) return null;
    const place = departmentPlace(department?.uuid ?? null);
    const expanded = teams.length ? !collapsed.has(place) : undefined;
    const actions: EntityRowAction[] = [
      {
        id: "add",
        label: t("departments.tree.add_team"),
        icon: Plus,
        permission: permissions.tenant.teams.write,
        onSelect: () => setAdding({ place, name: department?.name ?? null }),
      },
    ];
    if (department)
      actions.push(
        {
          id: "members",
          label: t("departments.tree.members"),
          icon: Users,
          onSelect: () =>
            setMembers({
              kind: "department",
              uuid: department.uuid,
              name: department.name,
            }),
        },
        {
          id: "open",
          label: t("departments.tree.open"),
          icon: ExternalLink,
          onSelect: () =>
            router.push(routes.cms.departments.detail(department.uuid)),
        },
      );
    return (
      <li key={place}>
        <TreeRow
          place={place}
          depth={0}
          name={department?.name ?? t("departments.tree.no_department")}
          color={department?.color}
          memberCount={department?.member_count}
          droppable={dropPlaces.has(place)}
          expanded={expanded}
          onToggle={() => toggle(place)}
          actions={actions}
        />
        {expanded ? <ul>{teams.map((team) => teamRow(team, 1))}</ul> : null}
      </li>
    );
  };

  const onDragEnd = ({ active, over }: DragEndEvent) => {
    setDragged(null);
    const team = active.data.current?.team as TreeTeam | undefined;
    if (team && over) setMoving({ team, place: over.id as Place });
  };

  return (
    <div className="space-y-3">
      <p className="text-muted-foreground text-sm">
        {t(canWrite ? "departments.tree.hint" : "departments.tree.hint_read")}
      </p>
      <DndContext
        sensors={sensors}
        collisionDetection={pointerWithin}
        onDragStart={({ active }) =>
          setDragged((active.data.current?.team as TreeTeam) ?? null)
        }
        onDragEnd={onDragEnd}
        onDragCancel={() => setDragged(null)}
      >
        <ul className="rounded-lg border p-2">{nodes.map(departmentRow)}</ul>
        <DragOverlay dropAnimation={null}>
          {dragged ? (
            <div className="bg-popover flex w-fit items-center gap-2 rounded-md border px-3 py-1.5 text-sm shadow-md">
              <TeamColorDot color={dragged.color} />
              {dragged.name}
            </div>
          ) : null}
        </DragOverlay>
      </DndContext>

      <AddTeamDialog target={adding} onClose={() => setAdding(null)} />
      <MoveTeamDialog
        tree={tree}
        target={moving}
        onClose={() => setMoving(null)}
      />
      <DeleteDialog
        open={Boolean(deleting)}
        title={t("departments.tree.delete_title", {
          name: deleting?.name ?? "",
        })}
        description={t("departments.tree.delete_description")}
        isPending={remove.isPending}
        onCancel={() => setDeleting(null)}
        onConfirm={() => {
          if (!deleting) return;
          remove.mutate(deleting.uuid, { onSettled: () => setDeleting(null) });
        }}
      />
      <EntityDrawer
        open={Boolean(members)}
        onOpenChange={(open) => !open && setMembers(null)}
        title={members?.name ?? ""}
        description={t("departments.tree.members")}
        size="xl"
      >
        <div className="px-4">
          {members?.kind === "department" ? (
            <DepartmentMembersTab uuid={members.uuid} />
          ) : null}
          {members?.kind === "team" ? (
            <TeamMembers uuid={members.uuid} />
          ) : null}
        </div>
      </EntityDrawer>
    </div>
  );
}
