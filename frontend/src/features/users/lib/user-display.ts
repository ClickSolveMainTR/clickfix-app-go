import type { PublicUser } from "@/features/users/services/users.service";

export function userFullName(user: Pick<PublicUser, "name" | "surname">) {
  return `${user.name} ${user.surname}`.trim();
}

export function userInitials(user: Pick<PublicUser, "name" | "surname">) {
  return `${user.name.charAt(0)}${user.surname.charAt(0)}`.toUpperCase();
}

/**
 * Status label. Somebody who closed their account has left ("departed"); a user
 * an admin disabled has not.
 */
export function userStatusKey(user: {
  status: string;
  deactivated_at?: string;
}) {
  return user.status === "disabled" && user.deactivated_at
    ? "users.status.departed"
    : `users.status.${user.status}`;
}
