import {
  clearAuthSessionCookie,
  getApiTokens,
  getOrgSSOGrant,
  persistApiTokens,
} from "@/lib/server/auth-tokens";
import {
  forwardAttribution,
  isSignupPath,
  markConversion,
  revalidateMarketing,
} from "@/lib/server/marketing-proxy";
import {
  sharedRefresh,
  type RefreshResult,
} from "@/lib/server/refresh-single-flight";
import {
  clientIpFromHeaders,
  fetchUpstream,
  fetchUpstreamStream,
} from "@/lib/server/upstream";
import { proxyResponse } from "@/lib/server/upstream-resilience";

type TokensData = {
  access_token?: string;
  refresh_token?: string;
  expires_in?: number;
  access_expires_at?: string;
};

type Envelope = {
  success?: boolean;
  data?: TokensData & Record<string, unknown>;
  meta?: unknown;
  error?: unknown;
};

type SessionSwitchData = {
  user_uuid?: string;
  email?: string;
  impersonator_uuid?: string | null;
};

/** Paths whose successful response updates the NextAuth JWT token pair. */
function isAuthTokenPath(path: string) {
  if (path === "auth/refresh") return true;
  if (path === "auth/impersonation/stop") return true;
  return path.startsWith("platform/users/") && path.endsWith("/impersonate");
}

/** Public auth endpoints that must not send Bearer. */
const AUTH_PUBLIC_TOKEN_PATHS = new Set(["auth/refresh", "auth/register"]);

function isAuthPublicTokenPath(path: string) {
  return AUTH_PUBLIC_TOKEN_PATHS.has(path);
}

function isLogoutPath(path: string) {
  return path === "auth/logout";
}

function isSessionInvalidatePath(path: string) {
  return (
    path === "auth/password/change" ||
    path === "auth/password/reset" ||
    path === "auth/account/deactivate"
  );
}

function isRefreshPath(path: string) {
  return path === "auth/refresh";
}

function wantsBinaryStream(path: string) {
  return (
    path.includes("platform/storage/objects/download") ||
    path.includes("platform/storage/objects/preview") ||
    path.startsWith("public/storage/") ||
    path.startsWith("public/desktop/files/") ||
    /^public\/help\/[^/]+\/logo$/.test(path)
  );
}

function wantsEventStream(request: Request) {
  const accept = request.headers.get("accept") ?? "";
  return accept.includes("text/event-stream");
}

function encodeJson(value: unknown): string {
  return JSON.stringify(value);
}

function parseJson(buffer: ArrayBuffer): Envelope | null {
  try {
    const text = new TextDecoder().decode(buffer);
    if (!text) return null;
    return JSON.parse(text) as Envelope;
  } catch {
    return null;
  }
}

function stripTokens(envelope: Envelope): Envelope {
  if (!envelope.data || typeof envelope.data !== "object") return envelope;
  const data = { ...envelope.data };
  delete data.access_token;
  delete data.refresh_token;
  return {
    ...envelope,
    data: {
      ...data,
      authenticated: true,
    },
  };
}

function resolveAccessMaxAge(data: TokensData | undefined): number | undefined {
  if (typeof data?.expires_in === "number" && data.expires_in > 0) {
    return data.expires_in;
  }
  return undefined;
}

async function persistTokensFromEnvelope(envelope: Envelope | null) {
  const access = envelope?.data?.access_token;
  const refresh = envelope?.data?.refresh_token;
  if (!access || !refresh) return false;

  const sessionPayload = envelope?.data?.session as
    SessionSwitchData | undefined;
  const existing = await getApiTokens();
  const userId = sessionPayload?.user_uuid ?? existing.userId;
  if (!userId) return false;

  const impersonatorUuid =
    sessionPayload !== undefined
      ? (sessionPayload.impersonator_uuid ?? null)
      : existing.impersonatorUuid;

  await persistApiTokens({
    accessToken: access,
    refreshToken: refresh,
    userId,
    email: sessionPayload?.email ?? existing.email,
    impersonatorUuid,
    expiresIn: resolveAccessMaxAge(envelope?.data),
  });
  return true;
}

/** One upstream rotation per refresh token, shared by concurrent requests. */
function rotateRefreshToken(
  refreshToken: string,
  forwardedFor: string | null,
): Promise<RefreshResult> {
  return sharedRefresh(refreshToken, async (token) => {
    const headers = new Headers({
      Accept: "application/json",
      "Content-Type": "application/json",
    });
    // Rate limits and session rows key on the client IP (first caller's).
    if (forwardedFor) headers.set("X-Forwarded-For", forwardedFor);
    const result = await fetchUpstream("auth/refresh", {
      method: "POST",
      headers,
      body: encodeJson({ refresh_token: token }),
    });
    return { status: result.status, body: result.body };
  });
}

async function refreshViaUpstream(
  forwardedFor: string | null,
): Promise<boolean> {
  const { refreshToken, userId } = await getApiTokens();
  if (!refreshToken || !userId) return false;

  // Do not clear the session cookie on failure: a concurrent response may
  // already have written a valid rotated pair, and the browser's own refresh
  // flow signs out when the session is really gone.
  const result = await rotateRefreshToken(refreshToken, forwardedFor);
  if (result.status >= 400) return false;
  return persistTokensFromEnvelope(parseJson(result.body));
}

function buildUpstreamBody(
  path: string,
  method: string,
  incoming: ArrayBuffer,
  refreshToken: string | null,
): BodyInit | null {
  if (method === "GET" || method === "HEAD") return null;

  if (isRefreshPath(path)) {
    return encodeJson({ refresh_token: refreshToken ?? "" });
  }

  if (isLogoutPath(path)) {
    let clientBody: Record<string, unknown> = {};
    try {
      const text = new TextDecoder().decode(incoming);
      if (text) clientBody = JSON.parse(text) as Record<string, unknown>;
    } catch {
      clientBody = {};
    }
    return encodeJson({
      ...clientBody,
      refresh_token: refreshToken ?? clientBody.refresh_token ?? "",
    });
  }

  return incoming.byteLength > 0 ? incoming : null;
}

/**
 * Response headers forwarded to the browser. Content-Length is only kept for
 * untouched binary passthrough bodies: buffered bodies may be rewritten (auth
 * token paths strip tokens, so the JSON gets shorter) and fetch() transparently
 * decompresses encoded bodies, so forwarding the upstream length there makes
 * browsers fail with ERR_CONTENT_LENGTH_MISMATCH. Without it the runtime sets
 * the correct length (or chunked encoding) itself.
 */
function passthroughHeaders(
  upstream: Headers,
  { keepLength = false }: { keepLength?: boolean } = {},
): Headers {
  const out = new Headers();
  const allow = [
    "content-type",
    "content-disposition",
    "cache-control",
    "location",
    "x-request-id",
    "x-content-type-options",
    "content-security-policy",
  ] as const;
  for (const key of allow) {
    const value = upstream.get(key);
    if (value) out.set(key, value);
  }
  const length = upstream.get("content-length");
  if (keepLength && length && !upstream.get("content-encoding")) {
    out.set("content-length", length);
  }
  return out;
}

function streamPassthroughHeaders(upstream: Headers): Headers {
  const out = passthroughHeaders(upstream);
  if (!out.has("content-type")) {
    out.set("Content-Type", "text/event-stream");
  }
  out.set("Cache-Control", "no-cache, no-transform");
  out.set("Connection", "keep-alive");
  out.set("X-Accel-Buffering", "no");
  return out;
}

async function proxyBuffered(
  path: string,
  pathWithQuery: string,
  request: Request,
  headers: Headers,
  body: BodyInit | null,
  refreshToken: string | null,
): Promise<Response> {
  let result =
    isRefreshPath(path) && refreshToken
      ? {
          ...(await rotateRefreshToken(
            refreshToken,
            headers.get("X-Forwarded-For"),
          )),
          headers: new Headers({ "Content-Type": "application/json" }),
        }
      : await fetchUpstream(pathWithQuery, {
          method: request.method,
          headers,
          body,
        });

  if (
    result.status === 401 &&
    Boolean(refreshToken) &&
    !isAuthPublicTokenPath(path) &&
    !isLogoutPath(path)
  ) {
    const refreshed = await refreshViaUpstream(headers.get("X-Forwarded-For"));
    if (refreshed) {
      const { accessToken: nextAccess } = await getApiTokens();
      if (nextAccess) headers.set("Authorization", `Bearer ${nextAccess}`);
      result = await fetchUpstream(pathWithQuery, {
        method: request.method,
        headers,
        body,
      });
    }
  }

  if (
    isLogoutPath(path) ||
    (result.status < 400 && isSessionInvalidatePath(path))
  ) {
    await clearAuthSessionCookie();
  }

  let responseBody: ArrayBuffer | string = result.body;
  const envelope = parseJson(result.body);

  if (result.status < 400 && isAuthTokenPath(path)) {
    await persistTokensFromEnvelope(envelope);
    if (envelope) {
      responseBody = JSON.stringify(stripTokens(envelope));
    }
  }

  return proxyResponse(responseBody, {
    status: result.status,
    headers: passthroughHeaders(result.headers),
  });
}

async function proxyStream(
  path: string,
  pathWithQuery: string,
  request: Request,
  headers: Headers,
  body: BodyInit | null,
  refreshToken: string | null,
): Promise<Response> {
  const binary = wantsBinaryStream(path);
  if (!binary && !headers.get("Accept")?.includes("text/event-stream")) {
    headers.set("Accept", "text/event-stream");
  }

  let result = await fetchUpstreamStream(pathWithQuery, {
    method: request.method,
    headers,
    body,
    signal: request.signal,
  });

  if (
    result.status === 401 &&
    Boolean(refreshToken) &&
    !isAuthPublicTokenPath(path)
  ) {
    await result.body?.cancel().catch(() => undefined);
    const refreshed = await refreshViaUpstream(headers.get("X-Forwarded-For"));
    if (refreshed) {
      const { accessToken: nextAccess } = await getApiTokens();
      if (nextAccess) headers.set("Authorization", `Bearer ${nextAccess}`);
      result = await fetchUpstreamStream(pathWithQuery, {
        method: request.method,
        headers,
        body,
        signal: request.signal,
      });
    }
  }

  const contentType = result.headers.get("content-type") ?? "";
  if (binary || !contentType.includes("text/event-stream")) {
    if (binary) {
      return proxyResponse(result.body, {
        status: result.status,
        headers: passthroughHeaders(result.headers, { keepLength: true }),
      });
    }
    const chunks: Uint8Array[] = [];
    if (result.body) {
      const reader = result.body.getReader();
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        if (value) chunks.push(value);
      }
    }
    const total = chunks.reduce((n, c) => n + c.byteLength, 0);
    const merged = new Uint8Array(total);
    let offset = 0;
    for (const chunk of chunks) {
      merged.set(chunk, offset);
      offset += chunk.byteLength;
    }
    return proxyResponse(merged, {
      status: result.status,
      headers: passthroughHeaders(result.headers),
    });
  }

  return proxyResponse(result.body, {
    status: result.status,
    headers: streamPassthroughHeaders(result.headers),
  });
}

function jsonError(status: number, code: string, message: string): Response {
  return Response.json(
    { success: false, error: { code, message } },
    { status },
  );
}

/**
 * Reject path segments that could escape `/v1/*` once the upstream URL is
 * normalised (`..`, encoded slashes) and server-to-server adapter routes that
 * must never be reachable from the browser.
 */
export function isForbiddenProxyPath(
  segments: string[],
  opts: { nativeClient?: boolean } = {},
): boolean {
  for (const seg of segments) {
    if (seg === "" || seg === "." || seg === "..") return true;
    if (/[/\\%?#]/.test(seg)) return true;
  }
  if (segments[0] === "internal") return true;
  const path = segments.join("/");
  // QR sign-in exchange returns raw API tokens: only the NextAuth server
  // (qr-login credentials provider) may call it, never browser JS.
  if (path === "auth/qr/exchange") return true;
  // Desktop web view session (CF-234): only the /desktop/session route
  // handler calls it, server side.
  if (path === "auth/desktop/web-session") return true;
  // Desktop code exchange returns raw tokens to the desktop app (native
  // client, /api/mobile); browser JS on the panel never redeems a code.
  return !opts.nativeClient && path === "auth/desktop/exchange";
}

const WEBHOOK_HEADERS = [
  "x-hub-signature-256",
  "x-hub-signature",
  "x-github-event",
  "linear-signature",
  "sentry-hook-signature",
  "sentry-hook-resource",
  "x-webhook-secret",
];

/** Edge geo headers forwarded for the QR sign-in approval screen. */
const QR_GEO_HEADERS = ["cf-ipcountry", "cf-ipcity", "cf-region"] as const;

/** Same shape the API accepts (internal/platform/reqid). */
const REQUEST_ID = /^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$/;

function isQRSessionCreatePath(path: string, method: string) {
  return method.toUpperCase() === "POST" && path === "auth/qr/sessions";
}

/** Organization (tenant) of a /v1/tenant/* request: slug or uuid. */
const ORGANIZATION_HEADER = "X-Organization";

function isTenantPath(segments: string[]) {
  return segments[0] === "tenant" || segments[0] === "work";
}

const SAFE_METHODS = new Set(["GET", "HEAD", "OPTIONS"]);

/**
 * CSRF defence for cookie-authenticated BFF mutations: browsers send
 * Sec-Fetch-Site / Origin on cross-site requests; only same-origin callers
 * may mutate. Requests without either header (non-browser clients) pass.
 */
export function isCrossSiteMutation(request: Request): boolean {
  if (SAFE_METHODS.has(request.method.toUpperCase())) return false;
  const site = request.headers.get("sec-fetch-site");
  if (site) return site !== "same-origin" && site !== "none";
  const origin = request.headers.get("origin");
  if (!origin || origin === "null") return origin === "null";
  const host =
    request.headers.get("x-forwarded-host") ?? request.headers.get("host");
  try {
    return !host || new URL(origin).host !== host.split(",")[0]!.trim();
  } catch {
    return true;
  }
}

export async function proxyToUpstream(
  pathSegments: string[],
  request: Request,
): Promise<Response> {
  if (isForbiddenProxyPath(pathSegments)) {
    return jsonError(404, "NOT_FOUND", "Not found");
  }
  if (isCrossSiteMutation(request)) {
    return jsonError(
      403,
      "CROSS_SITE_REQUEST_BLOCKED",
      "Cross-site requests are not allowed",
    );
  }
  const path = pathSegments.join("/");
  const url = new URL(request.url);
  const pathWithQuery = `${path}${url.search}`;

  const incomingBody =
    request.method === "GET" || request.method === "HEAD"
      ? new ArrayBuffer(0)
      : await request.arrayBuffer();

  const tokens = await getApiTokens();
  const { accessToken } = tokens;
  let { refreshToken } = tokens;

  const headers = new Headers();
  const accept = request.headers.get("accept");
  const contentType = request.headers.get("content-type");
  if (accept) headers.set("Accept", accept);
  else headers.set("Accept", "application/json");
  if (contentType) headers.set("Content-Type", contentType);
  // Go rate limits and audit rows key on the client IP; without this every
  // request would share the BFF's address (one global bucket).
  const clientIp = clientIpFromHeaders(request.headers);
  if (clientIp) headers.set("X-Forwarded-For", clientIp);
  // A well-formed correlation id from the browser is kept so the API's log
  // lines carry the id the console shows; anything else gets a server id.
  const requestId = request.headers.get("x-request-id");
  if (requestId && REQUEST_ID.test(requestId))
    headers.set("X-Request-ID", requestId);
  // Webhooks have no session: the API checks the signature the sender put in
  // these headers, so they must reach it.
  if (pathSegments[0] === "webhooks") {
    for (const name of WEBHOOK_HEADERS) {
      const value = request.headers.get(name);
      if (value) headers.set(name, value);
    }
  }
  if (isQRSessionCreatePath(path, request.method)) {
    // The phone shows which browser / where the sign-in request comes from.
    const userAgent = request.headers.get("user-agent");
    if (userAgent) headers.set("User-Agent", userAgent);
    for (const name of QR_GEO_HEADERS) {
      const value = request.headers.get(name);
      if (value) headers.set(name, value);
    }
  }
  if (accessToken && !isAuthPublicTokenPath(path)) {
    headers.set("Authorization", `Bearer ${accessToken}`);
  }
  const signup = isSignupPath(path, request.method);
  if (signup) forwardAttribution(request, headers);

  // Only tenant routes read the organization header; it is never forwarded
  // elsewhere.
  if (isTenantPath(pathSegments)) {
    const organization = request.headers.get(ORGANIZATION_HEADER)?.trim();
    if (organization) {
      headers.set(ORGANIZATION_HEADER, organization);
      // An organization SSO sign-in (CF-128) answers this organization's
      // tenant routes with its own token. It has no refresh: once it
      // expires the API asks for SSO again (ORGANIZATION_SSO_REQUIRED).
      const grant = accessToken ? await getOrgSSOGrant(organization) : null;
      if (grant) {
        headers.set("Authorization", `Bearer ${grant.token}`);
        refreshToken = null;
      }
    }
  }

  const body = buildUpstreamBody(
    path,
    request.method,
    incomingBody,
    refreshToken,
  );

  if (wantsEventStream(request) || wantsBinaryStream(path)) {
    return proxyStream(
      path,
      pathWithQuery,
      request,
      headers,
      body,
      refreshToken,
    );
  }

  const response = await proxyBuffered(
    path,
    pathWithQuery,
    request,
    headers,
    body,
    refreshToken,
  );
  revalidateMarketing(path, request.method, response.status);
  return signup ? markConversion(response) : response;
}
