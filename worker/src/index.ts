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

// 8. High-Performance Segment Proxy with Bunny CDN Edge Caching
const handleSegmentProxy = async (c: any) => {
  const targetUrl = c.req.query('url');
  if (!targetUrl) {
    return c.text('missing url query parameter', 400);
  }

  try {
    const parsed = new URL(targetUrl);
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return c.text('invalid protocol', 400);
    }

    const headers: Record<string, string> = {
      'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/128.0.0.0 Safari/537.36',
      'Referer': 'https://netmirror.app/',
    };

    // Do NOT forward Range headers for HLS segments: each segment is an atomic 5s chunk.
    // Fetching the whole chunk guarantees CDNs never cache a 206 partial slice as a 200 response.

    const resp = await fetch(targetUrl, {
      method: 'GET',
      headers,
    });

    const respHeaders = new Headers(resp.headers);
    respHeaders.set('Access-Control-Allow-Origin', '*');
    respHeaders.set('Access-Control-Allow-Headers', '*');
    respHeaders.set('Cache-Control', 'public, max-age=604800, immutable');
    respHeaders.set('Accept-Ranges', 'bytes');
    // NetMirror disguises MPEG-TS packets as .jpg or .js; always force video/mp2t for player extractors
    respHeaders.set('Content-Type', 'video/mp2t');

    return new Response(resp.body, {
      status: resp.status,
      headers: respHeaders,
    });
  } catch (err: any) {
    console.error('Segment proxy error:', err);
    return c.text(`Segment proxy error: ${err?.message || err}`, 502);
  }
};

app.get('/v1/hls/segment/*', handleSegmentProxy);
app.get('/v1/hls/segment', handleSegmentProxy);
app.get('/v1/hls/segment.ts', handleSegmentProxy);

// 9. Relay / Fallback Proxy to Go Backend (Feeds, HLS playlists, Subtitles)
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
  headers['x-forwarded-host'] = 'backend.hprime.xyz';
  headers['x-forwarded-proto'] = 'https';

  try {
    const upstreamRes = await origin.fetchOrigin(path + search, {
      method: c.req.method,
      headers,
      body: c.req.method !== 'GET' && c.req.method !== 'HEAD' ? await c.req.raw.arrayBuffer() : undefined,
    });

    const respHeaders = new Headers(upstreamRes.headers);
    respHeaders.set('Access-Control-Allow-Origin', '*');
    if (path.endsWith('.m3u8') || path.includes('/v1/hls/')) {
      respHeaders.set('Cache-Control', 'no-cache, no-store, must-revalidate');
    }
    return new Response(upstreamRes.body, {
      status: upstreamRes.status,
      headers: respHeaders,
    });
  } catch (err: any) {
    console.error('Upstream proxy error for ' + path + ':', err);
    return c.json({ success: false, error: 'Origin service unavailable', details: err?.message || String(err) }, 502);
  }
});

export default app;
