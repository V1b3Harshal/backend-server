export interface Env {
  RENDER_BACKEND_URL: string; // e.g. https://backend-server-b3uo.onrender.com
  API_KEY?: string;           // Optional administrative bearer secret
  APP_SECRET?: string;        // Shared HMAC secret for Android client signing
}

const DEFAULT_APP_SECRET = "CNC_v2_9f81a74e92b3c401e6a75824b";

async function verifyHmac(secret: string, message: string, expectedHex: string): Promise<boolean> {
  try {
    const enc = new TextEncoder();
    const key = await crypto.subtle.importKey(
      "raw",
      enc.encode(secret),
      { name: "HMAC", hash: "SHA-256" },
      false,
      ["sign"]
    );
    const sigBuffer = await crypto.subtle.sign("HMAC", key, enc.encode(message));
    const hex = Array.from(new Uint8Array(sigBuffer))
      .map((b) => b.toString(16).padStart(2, "0"))
      .join("");
    return hex.toLowerCase() === expectedHex.toLowerCase();
  } catch {
    return false;
  }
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
          "Access-Control-Allow-Methods": "GET, POST, OPTIONS",
          "Access-Control-Allow-Headers": "Authorization, X-App-Timestamp, X-App-Signature, Content-Type, Accept",
        },
      });
    }

    // Health check endpoint
    if (url.pathname === "/health" || url.pathname === "/ping") {
      return new Response(JSON.stringify({ status: "edge-ok", timestamp: Date.now() }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      });
    }

    const backendBase = (env.RENDER_BACKEND_URL || "https://backend-server-b3uo.onrender.com").replace(/\/+$/, "");
    const targetURL = `${backendBase}${url.pathname}${url.search}`;

    // Pass through telemetry and logs without requiring client HMAC signatures
    const isTelemetryOrLogs = url.pathname.startsWith("/v1/telemetry") || url.pathname.startsWith("/v1/logs");

    if (isTelemetryOrLogs) {
      try {
        const fReq = new Request(targetURL, {
          method: request.method,
          headers: request.headers,
          body: request.method === "POST" ? request.body : undefined,
        });
        const res = await fetch(fReq);
        return new Response(await res.text(), {
          status: res.status,
          headers: {
            "Content-Type": res.headers.get("Content-Type") || "application/json",
            "Access-Control-Allow-Origin": "*",
          },
        });
      } catch (err: unknown) {
        const msg = err instanceof Error ? err.message : String(err);
        return new Response(JSON.stringify({ error: "Telemetry proxy failed", details: msg }), {
          status: 502,
          headers: { "Content-Type": "application/json", "Access-Control-Allow-Origin": "*" },
        });
      }
    }

    if (request.method !== "GET") {
      return new Response(JSON.stringify({ error: "Method not allowed" }), {
        status: 405,
        headers: { "Content-Type": "application/json" },
      });
    }

    // Client Authentication Check
    const authHeader = request.headers.get("Authorization");
    const isBearerValid = env.API_KEY && authHeader === `Bearer ${env.API_KEY}`;

    if (!isBearerValid) {
      const appTimestamp = request.headers.get("X-App-Timestamp");
      const appSignature = request.headers.get("X-App-Signature");

      if (!appTimestamp || !appSignature) {
        return new Response(JSON.stringify({ error: "Missing authentication signature" }), {
          status: 401,
          headers: {
            "Content-Type": "application/json",
            "Access-Control-Allow-Origin": "*",
          },
        });
      }

      const clientTime = parseInt(appTimestamp, 10);
      const nowSec = Math.floor(Date.now() / 1000);
      // Replay prevention: Allow 120s maximum clock skew
      if (isNaN(clientTime) || Math.abs(nowSec - clientTime) > 120) {
        return new Response(JSON.stringify({ error: "Timestamp expired or invalid device clock" }), {
          status: 401,
          headers: {
            "Content-Type": "application/json",
            "Access-Control-Allow-Origin": "*",
          },
        });
      }

      const secret = env.APP_SECRET || DEFAULT_APP_SECRET;
      const message = `${request.method.toUpperCase()}:${url.pathname}:${url.search}:${appTimestamp}`;
      const isValid = await verifyHmac(secret, message, appSignature);
      if (!isValid) {
        return new Response(JSON.stringify({ error: "Invalid signature" }), {
          status: 401,
          headers: {
            "Content-Type": "application/json",
            "Access-Control-Allow-Origin": "*",
          },
        });
      }
    }

    // Cloudflare Edge Cache for Search and Resolve results
    const cache = caches.default;
    const cacheKey = new Request(url.toString(), request);
    const cachedResponse = await cache.match(cacheKey);
    if (cachedResponse) {
      return cachedResponse;
    }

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
