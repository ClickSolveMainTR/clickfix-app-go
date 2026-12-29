/** Roles that can be asked for (TMS-62), the lower one first. */
const REQUEST_ROLES = ["viewer", "editor"] as const;
export type RequestRole = (typeof REQUEST_ROLES)[number];

/**
 * What a person can ask for on a project they see; the API refuses the rest.
 * Permanent members cannot get temporary access, and an approval never lowers
 * a role. Asking for the role one has renews it.
 */
export function requestableRoles(
  project: { archived_at: string | null; can_edit: boolean },
  own: { role: string; expires_at: string | null } | undefined,
): RequestRole[] {
  if (project.archived_at) return [];
  if (!own) return project.can_edit ? [] : ["editor"];
  if (!own.expires_at || own.role === "manager") return [];
  return own.role === "editor" ? ["editor"] : [...REQUEST_ROLES];
}

/** An approval gives the role asked for or a lower one. */
export function grantableRoles(asked: RequestRole): RequestRole[] {
  return REQUEST_ROLES.slice(0, REQUEST_ROLES.indexOf(asked) + 1);
}
