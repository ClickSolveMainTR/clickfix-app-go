import type { DepartmentTree, TreeTeam } from "@/features/departments/types";
import type { TeamInput } from "@/features/teams/types";

export type TeamNode = TreeTeam & { children: TeamNode[] };

/** Top-level teams of one department; `department` null: teams without one. */
export type DepartmentNode = {
  department: DepartmentTree["departments"][number] | null;
  teams: TeamNode[];
};

/** Where a team can be put: `none`, `department:<uuid>` or `team:<uuid>`. */
export type Place = "none" | `department:${string}` | `team:${string}`;

export const teamPlace = (uuid: string): Place => `team:${uuid}`;
export const departmentPlace = (uuid: string | null): Place =>
  uuid ? `department:${uuid}` : "none";

/** Nests the flat, parent-first lists of the API; teams without a department come last. */
export function buildDepartmentTree(tree: DepartmentTree): DepartmentNode[] {
  const nodes = new Map<string, TeamNode>();
  for (const team of tree.teams)
    nodes.set(team.uuid, { ...team, children: [] });
  const top = new Map<string | null, TeamNode[]>();
  for (const node of nodes.values()) {
    const parent = node.parent_uuid ? nodes.get(node.parent_uuid) : undefined;
    if (parent) parent.children.push(node);
    else
      top.set(node.department_uuid, [
        ...(top.get(node.department_uuid) ?? []),
        node,
      ]);
  }
  return [
    ...tree.departments.map((department) => ({
      department,
      teams: top.get(department.uuid) ?? [],
    })),
    { department: null, teams: top.get(null) ?? [] },
  ];
}

/** The place a team is in now. */
export function currentPlace(team: TreeTeam): Place {
  return team.parent_uuid
    ? teamPlace(team.parent_uuid)
    : departmentPlace(team.department_uuid);
}

export type PlaceOption = {
  place: Place;
  /** Names from the department down; empty for "no department". */
  path: string[];
  departmentUuid: string | null;
};

/**
 * Places `team` can move to, in tree order: not where it is now, not itself
 * and not its own sub-teams.
 */
export function moveOptions(
  tree: DepartmentTree,
  team: TreeTeam,
): PlaceOption[] {
  const out: PlaceOption[] = [];
  const now = currentPlace(team);
  const add = (option: PlaceOption) => {
    if (option.place !== now) out.push(option);
  };
  const walk = (
    teams: TeamNode[],
    path: string[],
    departmentUuid: string | null,
  ) => {
    for (const node of teams) {
      if (node.uuid === team.uuid) continue;
      const own = [...path, node.name];
      add({ place: teamPlace(node.uuid), path: own, departmentUuid });
      walk(node.children, own, departmentUuid);
    }
  };
  for (const { department, teams } of buildDepartmentTree(tree)) {
    const uuid = department?.uuid ?? null;
    const path = department ? [department.name] : [];
    add({ place: departmentPlace(uuid), path, departmentUuid: uuid });
    walk(teams, path, uuid);
  }
  return out;
}

/**
 * Team fields that put a team in a place. Under a team only the parent is
 * sent: the department follows from it.
 */
export function placeInput(
  place: Place,
): Pick<TeamInput, "parent_uuid" | "department_uuid"> {
  if (place === "none") return { parent_uuid: null, department_uuid: null };
  const uuid = place.slice(place.indexOf(":") + 1);
  return place.startsWith("team:")
    ? { parent_uuid: uuid }
    : { parent_uuid: null, department_uuid: uuid };
}
