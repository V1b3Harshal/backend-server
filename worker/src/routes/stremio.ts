import { Hono } from 'hono';
import { Bindings, StremioManifest, StremioStreamsResponse, StremioCatalogResponse } from '../types';
import { OriginClient } from '../services/originClient';
import { maskAndAccelerateStreams } from '../services/bunnyRelay';

export const stremioRouter = new Hono<{ Bindings: Bindings }>();

const MANIFEST: StremioManifest = {
  id: 'xyz.hprime.stream',
  version: '2.1.0',
  name: 'HPrime Stream Hub',
  description: 'Ultra-fast global streaming with Bunny CDN edge acceleration, Cinemeta IMDb integration, and curated provider catalogs.',
  resources: ['catalog', 'meta', 'stream', 'subtitles'],
  types: ['movie', 'series', 'anime'],
  catalogs: [
    { type: 'movie', id: 'top', name: 'Popular Movies', extraSupported: ['search', 'genre', 'skip'] },
    { type: 'series', id: 'top', name: 'Popular Series', extraSupported: ['search', 'genre', 'skip'] },
    { type: 'movie', id: 'netflix', name: 'Netflix Movies', extraSupported: ['search', 'skip'] },
    { type: 'series', id: 'netflix', name: 'Netflix Series', extraSupported: ['search', 'skip'] },
    { type: 'movie', id: 'prime', name: 'Prime Video Movies', extraSupported: ['search', 'skip'] },
    { type: 'series', id: 'prime', name: 'Prime Video Series', extraSupported: ['search', 'skip'] },
    { type: 'movie', id: 'hotstar', name: 'Hotstar & Disney Movies', extraSupported: ['search', 'skip'] },
    { type: 'series', id: 'hotstar', name: 'Hotstar & Disney Series', extraSupported: ['search', 'skip'] },
    { type: 'movie', id: 'year', name: 'New Movies', extraSupported: ['search', 'genre', 'skip'] },
    { type: 'series', id: 'year', name: 'New Series', extraSupported: ['search', 'genre', 'skip'] },
    { type: 'movie', id: 'imdbRating', name: 'Top Rated Movies', extraSupported: ['search', 'genre', 'skip'] },
    { type: 'series', id: 'imdbRating', name: 'Top Rated Series', extraSupported: ['search', 'genre', 'skip'] },
  ],
  idPrefixes: ['tt', 'cnc_'],
  behaviorHints: {
    configurable: false,
    p2p: false,
  },
};

/**
 * GET /manifest.json
 * Dynamic Stremio Addon Protocol manifest proxied from backend origin
 */
stremioRouter.get('/manifest.json', async (c) => {
  const origin = new OriginClient(c.env);
  try {
    const res = await origin.fetchOrigin('/manifest.json', { method: 'GET' });
    if (res.ok) {
      const liveManifest = await res.json();
      c.header('Content-Type', 'application/json; charset=utf-8');
      c.header('Access-Control-Allow-Origin', '*');
      c.header('Cache-Control', 'public, max-age=1800');
      return c.json(liveManifest);
    }
  } catch (err) {
    console.warn('Failed to fetch manifest from origin, using fallback:', err);
  }

  c.header('Content-Type', 'application/json; charset=utf-8');
  c.header('Access-Control-Allow-Origin', '*');
  c.header('Cache-Control', 'public, max-age=1800');
  return c.json(MANIFEST);
});

/**
 * GET /catalog/:type/:id
 * Stremio catalog listings (Provider feeds + Cinemeta IMDb)
 */
stremioRouter.get('/catalog/:type/:id', async (c) => {
  const type = c.req.param('type');
  const rawId = c.req.param('id');
  const id = rawId.replace(/\.json$/, '');
  const origin = new OriginClient(c.env);

  // Check cache
  const cacheKey = `cat:v3:${type}:${id}`;
  if (c.env.CACHE) {
    try {
      const cached = await c.env.CACHE.get(cacheKey);
      if (cached) {
        c.header('Content-Type', 'application/json; charset=utf-8');
        c.header('Access-Control-Allow-Origin', '*');
        c.header('X-Cache-Status', 'HIT-KV');
        return c.newResponse(cached, 200);
      }
    } catch {
      // Ignore cache read errors
    }
  }

  // 1. If provider-specific catalog (netflix, prime, hotstar, etc.), query origin Go service directly
  const providerCatalogs = ['netflix', 'prime', 'hotstar', 'nf', 'pv', 'hs'];
  if (providerCatalogs.includes(id)) {
    const catalog = await origin.getCatalog(type, id);
    if (catalog && catalog.metas && catalog.metas.length > 0) {
      if (c.env.CACHE) {
        c.executionCtx?.waitUntil(
          c.env.CACHE.put(cacheKey, JSON.stringify(catalog), { expirationTtl: 1800 })
        );
      }
      c.header('Content-Type', 'application/json; charset=utf-8');
      c.header('Access-Control-Allow-Origin', '*');
      c.header('Cache-Control', 'public, max-age=1800');
      return c.json(catalog);
    }
  }

  // 2. Cinemeta standard catalogs (top, year, imdbRating)
  try {
    let cinemetaCat = id;
    if (id !== 'top' && id !== 'year' && id !== 'imdbRating') {
      cinemetaCat = 'top';
    }

    const cinemetaUrl = `https://v3-cinemeta.strem.io/catalog/${type}/${cinemetaCat}.json`;
    const resp = await fetch(cinemetaUrl, {
      headers: {
        'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36',
      },
    });

    if (resp.ok) {
      const data: any = await resp.json();
      if (data && Array.isArray(data.metas) && data.metas.length > 0) {
        if (c.env.CACHE) {
          c.executionCtx?.waitUntil(
            c.env.CACHE.put(cacheKey, JSON.stringify(data), { expirationTtl: 7200 })
          );
        }
        c.header('Content-Type', 'application/json; charset=utf-8');
        c.header('Access-Control-Allow-Origin', '*');
        c.header('Cache-Control', 'public, max-age=7200');
        return c.json(data);
      }
    }
  } catch (err) {
    console.warn('Cinemeta catalog fetch error:', err);
  }

  // 3. Fallback to Origin scraper service
  const catalog = await origin.getCatalog(type, id);
  if (c.env.CACHE && catalog.metas && catalog.metas.length > 0) {
    c.executionCtx?.waitUntil(
      c.env.CACHE.put(cacheKey, JSON.stringify(catalog), { expirationTtl: 3600 })
    );
  }

  c.header('Content-Type', 'application/json; charset=utf-8');
  c.header('Access-Control-Allow-Origin', '*');
  c.header('Cache-Control', 'public, max-age=3600');
  return c.json(catalog);
});

/**
 * GET /meta/:type/:id
 * Stremio metadata endpoint (Cinemeta resolver with IMDb tt... IDs, fallback to Origin)
 */
stremioRouter.get('/meta/:type/:id', async (c) => {
  const type = c.req.param('type');
  const rawId = c.req.param('id');
  const id = rawId.replace(/\.json$/, '');
  const origin = new OriginClient(c.env);

  const cacheKey = `meta:${type}:${id}`;
  if (c.env.CACHE) {
    try {
      const cached = await c.env.CACHE.get(cacheKey);
      if (cached) {
        c.header('Content-Type', 'application/json; charset=utf-8');
        c.header('Access-Control-Allow-Origin', '*');
        c.header('X-Cache-Status', 'HIT-KV');
        return c.newResponse(cached, 200);
      }
    } catch {
      // Ignore cache read errors
    }
  }

  if (id.startsWith('tt')) {
    try {
      const cinemetaUrl = `https://v3-cinemeta.strem.io/meta/${type}/${id}.json`;
      const resp = await fetch(cinemetaUrl, {
        headers: {
          'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36',
        },
      });

      if (resp.ok) {
        const bodyText = await resp.text();
        if (c.env.CACHE) {
          c.executionCtx?.waitUntil(
            c.env.CACHE.put(cacheKey, bodyText, { expirationTtl: 21600 })
          );
        }
        c.header('Content-Type', 'application/json; charset=utf-8');
        c.header('Access-Control-Allow-Origin', '*');
        c.header('Cache-Control', 'public, max-age=21600');
        return c.newResponse(bodyText, 200);
      }
    } catch (err) {
      console.warn('Cinemeta meta fetch error:', err);
    }
  }

  // Non-IMDb (e.g. cnc_...) or Cinemeta fallback: fetch from origin Go server
  try {
    const res = await origin.fetchOrigin(`/meta/${type}/${id}.json`, { method: 'GET' });
    if (res.ok) {
      const bodyText = await res.text();
      if (c.env.CACHE) {
        c.executionCtx?.waitUntil(
          c.env.CACHE.put(cacheKey, bodyText, { expirationTtl: 21600 })
        );
      }
      c.header('Content-Type', 'application/json; charset=utf-8');
      c.header('Access-Control-Allow-Origin', '*');
      c.header('Cache-Control', 'public, max-age=21600');
      return c.newResponse(bodyText, 200);
    }
  } catch (err) {
    console.warn('Origin meta fetch error:', err);
  }

  return c.json({
    meta: {
      id,
      type,
      name: id,
      poster: `https://images.metahub.space/poster/medium/${id}/img`,
      background: `https://images.metahub.space/background/medium/${id}/img`,
    },
  });
});

/**
 * GET /stream/:type/:id
 * Core stream resolution endpoint
 */
stremioRouter.get('/stream/:type/:id', async (c) => {
  const type = c.req.param('type');
  const rawId = c.req.param('id');
  const id = rawId.replace(/\.json$/, '');
  const origin = new OriginClient(c.env);

  let streamsResp: StremioStreamsResponse = { streams: [] };

  // 1. Check D1 SQLite stream_cache first
  if (c.env.DB) {
    try {
      const cached = await c.env.DB.prepare(
        'SELECT streams_json FROM stream_cache WHERE cache_key = ? AND expires_at > ?'
      ).bind(`stream:${type}:${id}`, Date.now()).first<{ streams_json: string }>();

      if (cached && cached.streams_json) {
        const parsed = JSON.parse(cached.streams_json) as StremioStreamsResponse;
        if (Array.isArray(parsed.streams) && parsed.streams.length > 0) {
          streamsResp = parsed;
        }
      }
    } catch (err) {
      console.warn('D1 cache lookup warning:', err);
    }
  }

  // 2. Fetch fresh streams from Origin scraper service if not in cache
  if (!streamsResp.streams || streamsResp.streams.length === 0) {
    streamsResp = await origin.getStreams(type, id);

    // Cache valid streams in D1 (12 hours)
    if (c.env.DB && streamsResp.streams && streamsResp.streams.length > 0) {
      const expiresAt = Date.now() + (12 * 3600 * 1000);
      const jsonStr = JSON.stringify(streamsResp);
      c.executionCtx?.waitUntil(
        c.env.DB.prepare(`
          INSERT INTO stream_cache (cache_key, media_id, streams_json, created_at, expires_at)
          VALUES (?, ?, ?, ?, ?)
          ON CONFLICT(cache_key) DO UPDATE SET
            streams_json = excluded.streams_json,
            expires_at = excluded.expires_at
        `).bind(`stream:${type}:${id}`, id, jsonStr, Date.now(), expiresAt).run()
      );
    }
  }

  // 3. Apply autonomous Bunny CDN relay, IP/server masking, and token security
  const securedStreams = await maskAndAccelerateStreams(streamsResp.streams || []);

  c.header('Content-Type', 'application/json; charset=utf-8');
  c.header('Access-Control-Allow-Origin', '*');
  c.header('Cache-Control', 'public, max-age=600');
  return c.json({ streams: securedStreams });
});

/**
 * GET /subtitles/:type/:id
 * Subtitles endpoint
 */
stremioRouter.get('/subtitles/:type/:id', async (c) => {
  const type = c.req.param('type');
  const rawId = c.req.param('id');
  const id = rawId.replace(/\.json$/, '');
  const origin = new OriginClient(c.env);
  const subs = await origin.getSubtitles(type, id);
  return c.json(subs);
});
