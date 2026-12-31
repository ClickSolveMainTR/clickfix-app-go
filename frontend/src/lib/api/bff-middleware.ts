import type { Middleware } from "openapi-fetch";

const ORGANIZATION_HEADER = "X-Organization";

/** Auth routes answer 401 themselves; refreshing on them would loop. */
const AUTH_ROUTES = ["/auth/login", "/auth/refresh", "/auth/logout"];

export type BffMiddlewareDeps = {
  /** Sends a repeated request; the global `fetch` in the app. */
  fetch: (request: Request) => Promise<Response>;
  /** Renews the session cookie; true when a new access token was issued. */
  refresh: () => Promise<boolean>;
  /** Asks the user to verify again; true when the step-up passed. */
  stepUp: () => Promise<boolean>;
  /** Called when the session cannot be renewed. */
  onAuthFailure: () => void | Promise<void>;
  /** The workspace's active organization, sent to tenant routes. */
  organizationSlug: () => string | null;
};

/**
 * Same-origin middleware of `apiClient`: default headers, the organization of
 * tenant routes, and one retry after a step-up (403 `STEP_UP_REQUIRED`) or a
 * session refresh (401).
 *
 * Sending a request uses up its body, so the request that went out cannot be
 * sent again. A copy is kept before sending and the retry sends that copy, so
 * `POST`, `PUT` and `PATCH` go out again with their body (CF-273). The module
 * imports nothing at runtime so that it can be tested on its own.
 */
export function createBffMiddleware(deps: BffMiddlewareDeps): Middleware {
  // Unsent copies of the requests that went out, by the request sent.
  const copies = new WeakMap<Request, Request>();

  const resend = (request: Request) => {
    const copy = copies.get(request);
    // A copy is sent once; a second retry would find its body used up too.
    copies.delete(request);
    return deps.fetch(
      new Request(copy ?? request, {
        headers: request.headers,
        credentials: "include",
      }),
    );
  };

  return {
    async onRequest({ request }) {
      const headers = new Headers(request.headers);
      if (!headers.has("Accept")) {
        headers.set("Accept", "application/json");
      }
      // Tenant routes are scoped by the workspace's active organization.
      const { pathname } = new URL(request.url);
      if (
        !headers.has(ORGANIZATION_HEADER) &&
        (pathname.includes("/v1/tenant/") ||
          pathname.endsWith("/v1/work") ||
          pathname.includes("/v1/work/"))
      ) {
        const slug = deps.organizationSlug();
        if (slug) headers.set(ORGANIZATION_HEADER, slug);
      }
      const sent = new Request(request, {
        headers,
        credentials: "include",
      });
      copies.set(sent, sent.clone());
      return sent;
    },

    async onResponse({ request, response }) {
      if (response.status === 403) {
        const payload = (await response
          .clone()
          .json()
          .catch(() => null)) as { error?: { code?: string } } | null;
        if (payload?.error?.code === "STEP_UP_REQUIRED") {
          if (await deps.stepUp()) return resend(request);
        }
      }

      if (response.status !== 401) {
        return response;
      }

      const { pathname } = new URL(request.url);
      if (AUTH_ROUTES.some((route) => pathname.endsWith(route))) {
        return response;
      }

      if (!(await deps.refresh())) {
        await deps.onAuthFailure();
        return response;
      }
      return resend(request);
    },
  };
}
