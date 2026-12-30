import { proxyToUpstream } from "@/lib/server/bff-proxy";

const SEGMENTS = ["channels", "messora", "oauth", "callback"];
const FAILED = "/channels?messora_error=session";

function redirect(location: string) {
  // A relative Location keeps the browser on the public origin even when
  // request.url carries the internal host behind the reverse proxy.
  return new Response(null, {
    status: 303,
    headers: { Location: location, "Cache-Control": "no-store" },
  });
}

/**
 * Messora sends the browser back here after the consent page (MCF-2). The
 * API finishes the OAuth exchange with the session of the person who
 * started it and answers where to go next; the browser is sent there.
 */
export async function GET(request: Request) {
  const upstream = new Request(request.url, {
    method: "GET",
    headers: { Accept: "application/json" },
  });
  let response: Response;
  try {
    response = await proxyToUpstream(SEGMENTS, upstream);
  } catch {
    return redirect(FAILED);
  }
  if (!response.ok) return redirect(FAILED);
  try {
    const body = (await response.json()) as {
      data?: { redirect_to?: unknown };
    };
    const target = body.data?.redirect_to;
    if (
      typeof target === "string" &&
      target.startsWith("/") &&
      !target.startsWith("//")
    ) {
      return redirect(target);
    }
  } catch {
    // fall through
  }
  return redirect(FAILED);
}
