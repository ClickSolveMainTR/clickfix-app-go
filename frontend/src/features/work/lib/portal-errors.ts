const BY_CODE: Record<string, string> = {
  INVALID_PORTAL_CODE: "code",
  RATE_LIMITED: "rate_limited",
  FILE_TOO_LARGE: "too_large",
  STORAGE_QUOTA_EXCEEDED: "quota",
  UNSUPPORTED_FILE_TYPE: "file_type",
  FILE_REJECTED: "file_rejected",
  SCAN_UNAVAILABLE: "scan_unavailable",
  PROJECT_ARCHIVED: "archived",
  PORTAL_PAUSED: "paused",
  UPSTREAM_UNAVAILABLE: "unavailable",
};

/** A proxy in front of the API may answer without a code. */
const BY_STATUS: Record<number, string> = {
  404: "not_found",
  413: "too_large",
  429: "rate_limited",
};

/** The text for a customer whose step in the portal was refused (TMS-47). */
export function portalErrorKey(error: unknown): string {
  const { code = "", status = 0 } = (error ?? {}) as {
    code?: string;
    status?: number;
  };
  return `work.portal.errors.${BY_CODE[code] ?? BY_STATUS[status] ?? "failed"}`;
}
