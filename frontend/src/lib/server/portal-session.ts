/**
 * The customer's support portal session in the browser (TMS-47). Dependency
 * free, so `portal-session.test.mjs` can load it with esbuild alone.
 */

const NAME = "clickfix-portal";
const TOKEN = /^[0-9a-f]{64}$/;

export function validPortalSegment(segment: string): boolean {
  return (
    segment !== "" &&
    segment !== "." &&
    segment !== ".." &&
    !/[/\\%?#;,\s]/.test(segment)
  );
}

/** The portal token in a Cookie header, or null. */
export function readPortalToken(header: string | null): string | null {
  for (const part of (header ?? "").split(";")) {
    const [name, value = ""] = part.trim().split("=");
    if (name === NAME && TOKEN.test(value)) return value;
  }
  return null;
}

/**
 * Set-Cookie value of a session; without a token it ends the session. The
 * path keeps the sessions of two organizations apart and off every other
 * request.
 */
export function portalCookie(
  organization: string,
  token: string | null,
  expiresAt: string | undefined,
  secure: boolean,
): string {
  const seconds = Math.floor((Date.parse(expiresAt ?? "") - Date.now()) / 1000);
  return [
    `${NAME}=${token ?? ""}`,
    `Path=/api/v1/work/portal/${encodeURIComponent(organization)}`,
    `Max-Age=${token && seconds > 0 ? seconds : 0}`,
    "HttpOnly",
    "SameSite=Lax",
    ...(secure ? ["Secure"] : []),
  ].join("; ");
}
