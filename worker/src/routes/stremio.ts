import { Hono } from 'hono';
import { Bindings, StremioManifest, StremioStreamsResponse, StremioCatalogResponse } from '../types';
import { OriginClient } from '../services/originClient';

export const stremioRouter = new Hono<{ Bindings: Bindings }>();

const MANIFEST: StremioManifest = {
  id: 'xyz.hprime.stream',
  version: '1.0.0',
  name: 'HPrime Stream Hub',
  description: 'High-performance edge stream resolution and multi-provider relay aggregator.',
  resources: ['catalog', 'meta', 'stream', 'subtitles'],
  types: ['movie', 'series', 'anime'],
  catalogs: [
    { type: 'movie', id: 'hprime_movies', name: 'HPrime Movies' },
    { type: 'series', id: 'hprime_series', name: 'HPrime Series' },
  ],
  idPrefixes: ['tt', 'cnc_'],
  behaviorHints: {
    configurable: false,
    p2p: false,
  },
};

/**
 * GET /manifest.json
 * Root Stremio Addon Protocol manifest
 */
stremioRouter.get('/manifest.json', (c) => {
  c.header('Content-Type', 'application/json; charset=utf-8');
  c.header('Access-Control-Allow-Origin', '*');
  c.header('Cache-Control', 'public, max-age=86400');
  return c.json(MANIFEST);
});

/**
 * GET /catalog/:type/:id
 * Stremio catalog listings
 */
stremioRouter.get('/catalog/:type/:id', async (c) => {
  const type = c.req.param('type');
  const rawId = c.req.param('id');
  const id = rawId.replace(/\.json$/, '');
  const origin = new OriginClient(c.env);

  // Check KV cache
  const cacheKey = `cat:${type}:${id}`;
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

  const catalog = await origin.getCatalog(type, id);

  if (c.env.CACHE && catalog.metas.length > 0) {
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
 * Stremio metadata endpoint
 */
stremioRouter.get('/meta/:type/:id', async (c) => {
  const type = c.req.param('type');
  const rawId = c.req.param('id');
  const id = rawId.replace(/\.json$/, '');

  // Basic fallback metadata generator for Stremio clients
  return c.json({
    meta: {
      id,
      type,
      name: id.startsWith('tt') ? `Title (${id})` : id,
      poster: `https://images.metahub.space/poster/medium/${id}/img`,
      background: `https://images.metahub.space/background/medium/${id}/img`,
    }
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

  // 1. Check D1 SQLite stream_cache first
  if (c.env.DB) {
    try {
      const cached = await c.env.DB.prepare(
        'SELECT streams_json FROM stream_cache WHERE cache_key = ? AND expires_at > ?'
      ).bind(`stream:${type}:${id}`, Date.now()).first<{ streams_json: string }>();

      if (cached && cached.streams_json) {
        c.header('Content-Type', 'application/json; charset=utf-8');
        c.header('Access-Control-Allow-Origin', '*');
        c.header('X-Cache-Status', 'HIT-D1');
        return c.newResponse(cached.streams_json, 200);
      }
    } catch (err) {
      console.warn('D1 cache lookup warning:', err);
    }
  }

  // 2. Fetch fresh streams from Origin Go scraper service
  const streamsResp = await origin.getStreams(type, id);

  // 3. Cache valid streams in D1 (12 hours)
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

  c.header('Content-Type', 'application/json; charset=utf-8');
  c.header('Access-Control-Allow-Origin', '*');
  c.header('Cache-Control', 'public, max-age=600');
  return c.json(streamsResp);
});

/**
 * GET /subtitles/:type/:id
 * Subtitles endpoint
 */
stremioRouter.get('/subtitles/:type/:id', async (c) => {
  return c.json({ subtitles: [] });
});
