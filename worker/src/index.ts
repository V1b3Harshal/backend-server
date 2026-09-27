export interface Env {
	RENDER_BACKEND_URL: string; // e.g. https://backend-server-b3uo.onrender.com
	API_KEY?: string; // Optional administrative bearer secret
	APP_SECRET?: string; // Shared HMAC secret for Android client signing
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
					"Access-Control-Allow-Headers":
						"Authorization, X-App-Timestamp, X-App-Signature, Content-Type, Accept",
				},
			});
		}

		// Health check endpoint
		if (url.pathname === "/health" || url.pathname === "/ping") {
			return new Response(
				JSON.stringify({ status: "edge-ok", timestamp: Date.now() }),
				{
					status: 200,
					headers: {
						"Content-Type": "application/json",
						"Access-Control-Allow-Origin": "*",
					},
				}
			);
		}

		const backendBase = (
			env.RENDER_BACKEND_URL || "https://backend-server-b3uo.onrender.com"
		).replace(/\/+$/, "");
		const targetURL = `${backendBase}${url.pathname}${url.search}`;

		// Pass through telemetry, logs, and HLS playlist relay without requiring client HMAC signatures
		const isUnsignedPassThrough =
			url.pathname.startsWith("/v1/telemetry") ||
			url.pathname.startsWith("/v1/logs") ||
			url.pathname.startsWith("/v1/hls") || url.pathname.startsWith("/v1/feed") || url.pathname.startsWith("/v1/subtitles");

		if (isUnsignedPassThrough) {
			try {
				const fReq = new Request(targetURL, {
					method: request.method,
					headers: request.headers,
					body: request.method === "POST" ? request.body : undefined,
				});
				const res = await fetch(fReq);
				return new Response(res.body, {
					status: res.status,
					headers: {
						"Content-Type":
							res.headers.get("Content-Type") || "application/vnd.apple.mpegurl",
						"Access-Control-Allow-Origin": "*",
					},
				});
			} catch (err: unknown) {
				const msg = err instanceof Error ? err.message : String(err);
				return new Response(
					JSON.stringify({ error: "Pass-through proxy failed", details: msg }),
					{
						status: 502,
						headers: {
							"Content-Type": "application/json",
							"Access-Control-Allow-Origin": "*",
						},
					}
				);
			}
		}

		// Require GET for upstream proxied queries
		if (request.method !== "GET") {
			return new Response(JSON.stringify({ error: "Method not allowed" }), {
				status: 405,
				headers: {
					"Content-Type": "application/json",
					"Access-Control-Allow-Origin": "*",
				},
			});
		}

		// Client App Signature Authentication
		const appTimestamp = request.headers.get("X-App-Timestamp");
		const appSignature = request.headers.get("X-App-Signature");

		if (!appTimestamp || !appSignature) {
			return new Response(
				JSON.stringify({ error: "Missing authentication signature" }),
				{
					status: 401,
					headers: {
						"Content-Type": "application/json",
						"Access-Control-Allow-Origin": "*",
					},
				}
			);
		}

		const clientTime = parseInt(appTimestamp, 10);
		const nowSec = Math.floor(Date.now() / 1000);

		// Replay prevention: Allow 120s maximum clock skew
		if (isNaN(clientTime) || Math.abs(nowSec - clientTime) > 120) {
			return new Response(
				JSON.stringify({ error: "Timestamp expired or invalid device clock" }),
				{
					status: 401,
					headers: {
						"Content-Type": "application/json",
						"Access-Control-Allow-Origin": "*",
					},
				}
			);
		}

		const query = url.search ? url.search : "";
		const message = `${request.method}:${url.pathname}:${query}:${appTimestamp}`;
		const appSecret = env.APP_SECRET || DEFAULT_APP_SECRET;

		const isValid = await verifyHmac(appSecret, message, appSignature);
		if (!isValid) {
			return new Response(
				JSON.stringify({ error: "Invalid signature" }),
				{
					status: 403,
					headers: {
						"Content-Type": "application/json",
						"Access-Control-Allow-Origin": "*",
					},
				}
			);
		}

		// Forward legitimate request to Render backend
		try {
			const backendReq = new Request(targetURL, {
				method: request.method,
				headers: request.headers,
			});

			const backendRes = await fetch(backendReq);
			return new Response(backendRes.body, {
				status: backendRes.status,
				headers: {
					"Content-Type":
						backendRes.headers.get("Content-Type") || "application/json",
					"Access-Control-Allow-Origin": "*",
				},
			});
		} catch (err: unknown) {
			const msg = err instanceof Error ? err.message : String(err);
			return new Response(
				JSON.stringify({ error: "Edge Gateway fetch failed", details: msg }),
				{
					status: 502,
					headers: {
						"Content-Type": "application/json",
						"Access-Control-Allow-Origin": "*",
					},
				}
			);
		}
	},
};
