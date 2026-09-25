export interface Env {
  RENDER_BACKEND_URL: string; // e.g. https://cncverse-service.onrender.com
  API_KEY?: string;           // Optional authentication secret
}

export default {
  async fetch(request: Request, env: Env, ctx: ExecutionContext): Promise<Response> {
    const url = new URL(request.url);

    // Global CORS
    if (request.method === "OPTIONS") {
      return new Response(null, {
        status: 204,
        headers: {
          "Access-Control-Allow-Origin": "*",
          "Access-Control-Allow-Methods": "GET, OPTIONS",
          "Access-Control-Allow-Headers": "*",
        },
      });
    }

    if (request.method !== "GET") {
      return new Response(JSON.stringify({ error: "Method not allowed" }), {
        status: 405,
        headers: { "Content-Type": "application/json" },
      });
    }

    // Optional API key enforcement
    if (env.API_KEY) {
      const authHeader = request.headers.get("Authorization");
      const keyParam = url.searchParams.get("key");
      if (authHeader !== `Bearer ${env.API_KEY}` && keyParam !== env.API_KEY) {
        return new Response(JSON.stringify({ error: "Unauthorized" }), {
          status: 401,
          headers: { "Content-Type": "application/json" },
        });
      }
    }

    // Health check endpoint
    if (url.pathname === "/health" || url.pathname === "/ping") {
      return new Response(JSON.stringify({ status: "edge-ok", timestamp: Date.now() }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    }

    // Cloudflare Edge Cache for Search and Resolve results
    const cache = caches.default;
    const cacheKey = new Request(url.toString(), request);
    const cachedResponse = await cache.match(cacheKey);
    if (cachedResponse) {
      return cachedResponse;
    }

    const backendBase = (env.RENDER_BACKEND_URL || "https://cncverse-service.onrender.com").replace(/\/+$/, "");
    const targetURL = `${backendBase}${url.pathname}${url.search}`;

    try {
      const res = await fetch(targetURL, {
        method: "GET",
        headers: {
          "Accept": "application/json",
          "User-Agent": "CNCVerse-CFWorker-Edge/1.0",
        },
      });

      if (!res.ok) {
        return new Response(await res.text(), {
          status: res.status,
          headers: {
            "Content-Type": "application/json",
            "Access-Control-Allow-Origin": "*",
          },
        });
      }

      const body = await res.text();
      const response = new Response(body, {
        status: res.status,
        headers: {
          "Content-Type": "application/json",
          "Access-Control-Allow-Origin": "*",
          // Edge caching TTL: 1h for info, 2h for resolve, 30m for search
          "Cache-Control": url.pathname.includes("/resolve")
            ? "public, max-age=7200, s-maxage=7200"
            : url.pathname.includes("/info")
            ? "public, max-age=3600, s-maxage=3600"
            : "public, max-age=1800, s-maxage=1800",
        },
      });

      // Store in Cloudflare Edge Cache
      ctx.waitUntil(cache.put(cacheKey, response.clone()));
      return response;
    } catch (err: unknown) {
      const message = err instanceof Error ? err.message : String(err);
      return new Response(JSON.stringify({ error: "Origin backend unreachable", details: message }), {
        status: 502,
        headers: {
          "Content-Type": "application/json",
          "Access-Control-Allow-Origin": "*",
        },
      });
    }
  },
};
