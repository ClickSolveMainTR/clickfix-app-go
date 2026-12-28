import { isCrossSiteMutation } from "@/lib/server/bff-proxy";
import {
  portalCookie,
  readPortalToken,
  validPortalSegment,
} from "@/lib/server/portal-session";
import { clientIpFromHeaders, fetchUpstream } from "@/lib/server/upstream";
import {
  isUpstreamNetworkError,
  proxyResponse,
  upstreamUnavailableResponse,
} from "@/lib/server/upstream-resilience";

/**
 * Support portal relay (TMS-47): `/api/v1/work/portal/{organization}/*` → Go
 * `/v1/work/portal/{organization}/*`. A customer is not a panel user, so this
 * route never reads or sends the app session. The portal token stays here:
 * sign-in puts it into an httpOnly cookie, and the browser never sees it.
 */

type RouteContext = {
  params: Promise<{ organization: string; path: string[] }>;
};

const PASS = ["content-type", "cache-control", "retry-after", "x-request-id"];

function refuse(status: number, code: string): Response {
  return Response.json(
    { success: false, error: { code, message: code } },
    { status, headers: { "Cache-Control": "no-store" } },
  );
}

type SignIn = { data?: { token?: string; expires_at?: string } };

async function handle(request: Request, context: RouteContext) {
  const { organization, path } = await context.params;
  if (![organization, ...path].every(validPortalSegment)) {
    return refuse(404, "NOT_FOUND");
  }
  if (isCrossSiteMutation(request)) {
    return refuse(403, "CROSS_SITE_REQUEST_BLOCKED");
  }
  const step = path.join("/");
  const signIn = step === "auth/verify";
  const token = readPortalToken(request.headers.get("cookie"));

  const headers = new Headers({ Accept: "application/json" });
  const type = request.headers.get("content-type");
  if (type) headers.set("Content-Type", type);
  // Rate limits key on the client's address.
  const ip = clientIpFromHeaders(request.headers);
  if (ip) headers.set("X-Forwarded-For", ip);
  if (token && !signIn) headers.set("Authorization", `Portal ${token}`);

  let result;
  try {
    result = await fetchUpstream(
      `work/portal/${encodeURIComponent(organization)}/${step}${new URL(request.url).search}`,
      {
        method: request.method,
        headers,
        body: request.method === "GET" ? null : await request.arrayBuffer(),
      },
    );
  } catch (error) {
    if (isUpstreamNetworkError(error)) return upstreamUnavailableResponse();
    throw error;
  }

  const out = new Headers();
  for (const name of PASS) {
    const value = result.headers.get(name);
    if (value) out.set(name, value);
  }
  const keep = (value: string | null, expiresAt?: string) =>
    out.append(
      "Set-Cookie",
      portalCookie(
        organization,
        value,
        expiresAt,
        process.env.NODE_ENV === "production",
      ),
    );

  let body: ArrayBuffer | string = result.body;
  if (signIn && result.status < 400) {
    const answer = JSON.parse(new TextDecoder().decode(result.body)) as SignIn;
    const { token: issued, ...data } = answer.data ?? {};
    if (!issued) return refuse(502, "UPSTREAM_UNAVAILABLE");
    keep(issued, data.expires_at);
    body = JSON.stringify({ ...answer, data });
  } else if (token && (step === "auth/logout" || result.status === 401)) {
    keep(null);
  }
  return proxyResponse(body, { status: result.status, headers: out });
}

export const GET = handle;
export const POST = handle;
