import { Hono } from 'hono';
import { cors } from 'hono/cors';
import { Bindings } from './types';
import { stremioRouter } from './routes/stremio';
import { authRouter } from './routes/auth';
import { syncRouter } from './routes/sync';
import { OriginClient } from './services/originClient';

const app = new Hono<{ Bindings: Bindings }>();

// 1. Global CORS Middleware
app.use('*', cors({
  origin: '*',
  allowMethods: ['GET', 'POST', 'PUT', 'DELETE', 'OPTIONS'],
  allowHeaders: ['Authorization', 'Content-Type', 'X-Device-Id', 'X-App-Version', 'X-Requested-With'],
  exposeHeaders: ['Content-Length', 'X-Cache-Status', 'Server-Timing'],
  maxAge: 86400,
}));

// 2. Request Timing Middleware
app.use('*', async (c, next) => {
  const start = Date.now();
  await next();
  const elapsed = Date.now() - start;
  c.header('Server-Timing', `edge;dur=${elapsed}`);
});

// 3. Health & Status
app.get('/health', (c) => c.json({ status: 'ok', service: 'hprime-edge-worker', timestamp: Date.now() }));
app.get('/ping', (c) => c.text('pong'));

// 4. Stremio Addon Protocol Routes
// Standard Stremio clients look at both root (/manifest.json) and prefixed (/stremio/manifest.json)
app.route('/stremio', stremioRouter);
app.route('/', stremioRouter);

// 5. Auth & Device Hardware Attestation Routes
app.route('/api/v1/auth', authRouter);

// 6. Multi-Device Playback Synchronization
app.route('/api/v1/sync', syncRouter);

// 7. Policy & Kill-switch Route
app.get('/api/v1/policy', async (c) => {
  let minVersion = '1.0.0';
  let latestVersion = '1.1.0';
  let killSwitch = false;

  if (c.env.DB) {
    try {
      const rows = await c.env.DB.prepare(
        "SELECT key, value FROM app_policy WHERE key IN ('min_app_version', 'latest_app_version', 'kill_switch')"
      ).all<{ key: string; value: string }>();

      if (rows && rows.results) {
        for (const row of rows.results) {
          if (row.key === 'min_app_version') minVersion = row.value;
          if (row.key === 'latest_app_version') latestVersion = row.value;
          if (row.key === 'kill_switch') killSwitch = row.value === 'true';
        }
      }
    } catch {
      // Fallback
    }
  }

  const deviceId = c.req.header('X-Device-Id') || 'unknown';

  return c.json({
    success: true,
    device_id: deviceId,
    status: killSwitch ? 'suspended' : 'active',
    min_version: minVersion,
    latest_version: latestVersion,
    kill_switch: killSwitch,
    server_time: Math.floor(Date.now() / 1000),
  });
});

// 8. Relay / Fallback Proxy to Go Backend (Feeds, HLS playlists, Subtitles)
app.all('/v1/*', async (c) => {
  const origin = new OriginClient(c.env);
  const path = c.req.path;
  const search = new URL(c.req.url).search;
  
  const headers: Record<string, string> = {};
  for (const [k, v] of Object.entries(c.req.header())) {
    if (k.toLowerCase() !== 'host') {
      headers[k] = v;
    }
  }

  try {
    const upstreamRes = await origin.fetchOrigin(`${path}${search}`, {
      method: c.req.method,
      headers,
      body: c.req.method !== 'GET' && c.req.method !== 'HEAD' ? await c.req.raw.arrayBuffer() : undefined,
    });

    const respHeaders = new Headers(upstreamRes.headers);
    respHeaders.set('Access-Control-Allow-Origin', '*');
    return new Response(upstreamRes.body, {
      status: upstreamRes.status,
      headers: respHeaders,
    });
  } catch (err: any) {
    console.error(`Upstream proxy error for ${path}:`, err);
    return c.json({ success: false, error: 'Origin service unavailable', details: err.message }, 502);
  }
});

export default app;
