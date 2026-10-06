import { Hono } from 'hono';
import { Bindings, StremioManifest, StremioStreamsResponse, StremioCatalogResponse, StremioStream } from '../types';
import { OriginClient } from '../services/originClient';
import { maskAndAccelerateStreams } from '../services/bunnyRelay';
import { resolveMXEdgeStreams } from '../services/mxResolver';

export const stremioRouter = new Hono<{ Bindings: Bindings }>();

const MANIFEST: StremioManifest = {
  id: 'xyz.hprime.cncverse',
  version: '2.2.0',
  name: 'HPrime Stream Hub',
  description: 'Ultra-fast global streaming with Bunny CDN edge acceleration, Cinemeta IMDb integration, and curated provider catalogs.',
  resources: ['catalog', 'meta', 'stream', 'subtitles'],
  types: ['movie', 'series', 'anime'],
  catalogs: [
    { type: 'movie', id: 'top', name: 'Popular Movies', extra: [{ name: 'search' }, { name: 'genre' }, { name: 'skip' }], extraSupported: ['search', 'genre', 'skip'] },
    { type: 'series', id: 'top', name: 'Popular Series', extra: [{ name: 'search' }, { name: 'genre' }, { name: 'skip' }], extraSupported: ['search', 'genre', 'skip'] },
    { type: 'movie', id: 'netflix', name: 'Netflix Movies', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'series', id: 'netflix', name: 'Netflix Series', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'movie', id: 'prime', name: 'Prime Video Movies', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'series', id: 'prime', name: 'Prime Video Series', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'movie', id: 'hotstar', name: 'Hotstar & Disney Movies', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'series', id: 'hotstar', name: 'Hotstar & Disney Series', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'movie', id: 'anime', name: 'Anime Movies', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'series', id: 'anime', name: 'Anime Series', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'series', id: 'mx_shows', name: 'MX Originals & Web Series', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'series', id: 'mx_thrillers', name: 'MX Crime Thrillers', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'movie', id: 'mx_movies', name: 'MX Bollywood Hits', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'movie', id: 'bollywood', name: 'Bollywood Movies', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'series', id: 'bollywood', name: 'Bollywood Series', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'movie', id: 'korean', name: 'K-Drama Movies', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'series', id: 'korean', name: 'K-Drama Series', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'movie', id: 'action', name: 'Action Movies', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'series', id: 'action', name: 'Action Series', extra: [{ name: 'skip' }], extraSupported: ['skip'] },
    { type: 'movie', id: 'year', name: 'New Movies', extra: [{ name: 'genre' }, { name: 'skip' }], extraSupported: ['genre', 'skip'] },
    { type: 'series', id: 'year', name: 'New Series', extra: [{ name: 'genre' }, { name: 'skip' }], extraSupported: ['genre', 'skip'] },
    { type: 'movie', id: 'imdbRating', name: 'Top Rated Movies', extra: [{ name: 'genre' }, { name: 'skip' }], extraSupported: ['genre', 'skip'] },
    { type: 'series', id: 'imdbRating', name: 'Top Rated Series', extra: [{ name: 'genre' }, { name: 'skip' }], extraSupported: ['genre', 'skip'] },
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
      const liveManifest: any = await res.json();
      if (Array.isArray(liveManifest.catalogs)) {
        liveManifest.catalogs = liveManifest.catalogs.map((cat: any) => {
          if (!cat.extra && Array.isArray(cat.extraSupported)) {
            cat.extra = cat.extraSupported.map((name: string) => ({ name, isRequired: false }));
          }
          return cat;
        });
      }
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

const CURATED_ANIME_MOVIES = [
  { id: 'tt11032374', type: 'movie', name: 'Demon Slayer - Mugen Train', poster: 'https://images.metahub.space/poster/medium/tt11032374/img', releaseInfo: '2020', imdbRating: '8.2', genres: ['Anime', 'Action', 'Fantasy'] },
  { id: 'tt5323662', type: 'movie', name: 'Your Name.', poster: 'https://images.metahub.space/poster/medium/tt5323662/img', releaseInfo: '2016', imdbRating: '8.4', genres: ['Anime', 'Romance', 'Drama'] },
  { id: 'tt0245429', type: 'movie', name: 'Spirited Away', poster: 'https://images.metahub.space/poster/medium/tt0245429/img', releaseInfo: '2001', imdbRating: '8.6', genres: ['Anime', 'Fantasy', 'Adventure'] },
  { id: 'tt15440620', type: 'movie', name: 'Suzume', poster: 'https://images.metahub.space/poster/medium/tt15440620/img', releaseInfo: '2022', imdbRating: '7.7', genres: ['Anime', 'Adventure', 'Fantasy'] },
  { id: 'tt14331144', type: 'movie', name: 'Jujutsu Kaisen 0', poster: 'https://images.metahub.space/poster/medium/tt14331144/img', releaseInfo: '2021', imdbRating: '7.8', genres: ['Anime', 'Action', 'Fantasy'] },
  { id: 'tt5311514', type: 'movie', name: 'A Silent Voice', poster: 'https://images.metahub.space/poster/medium/tt5311514/img', releaseInfo: '2016', imdbRating: '8.1', genres: ['Anime', 'Drama'] },
  { id: 'tt0347149', type: 'movie', name: "Howl's Moving Castle", poster: 'https://images.metahub.space/poster/medium/tt0347149/img', releaseInfo: '2004', imdbRating: '8.2', genres: ['Anime', 'Fantasy'] },
  { id: 'tt0119698', type: 'movie', name: 'Princess Mononoke', poster: 'https://images.metahub.space/poster/medium/tt0119698/img', releaseInfo: '1997', imdbRating: '8.3', genres: ['Anime', 'Adventure'] },
  { id: 'tt9426210', type: 'movie', name: 'Weathering with You', poster: 'https://images.metahub.space/poster/medium/tt9426210/img', releaseInfo: '2019', imdbRating: '7.5', genres: ['Anime', 'Fantasy'] },
  { id: 'tt0094625', type: 'movie', name: 'Akira', poster: 'https://images.metahub.space/poster/medium/tt0094625/img', releaseInfo: '1988', imdbRating: '8.0', genres: ['Anime', 'Sci-Fi', 'Action'] },
];

const CURATED_ANIME_SERIES = [
  { id: 'tt21209876', type: 'series', name: 'Solo Leveling', poster: 'https://images.metahub.space/poster/medium/tt21209876/img', releaseInfo: '2024', imdbRating: '8.4', genres: ['Anime', 'Action', 'Fantasy'] },
  { id: 'tt9335498', type: 'series', name: 'Demon Slayer: Kimetsu no Yaiba', poster: 'https://images.metahub.space/poster/medium/tt9335498/img', releaseInfo: '2019–', imdbRating: '8.6', genres: ['Anime', 'Action', 'Fantasy'] },
  { id: 'tt2560140', type: 'series', name: 'Attack on Titan', poster: 'https://images.metahub.space/poster/medium/tt2560140/img', releaseInfo: '2013–2023', imdbRating: '9.1', genres: ['Anime', 'Action', 'Drama'] },
  { id: 'tt12343534', type: 'series', name: 'Jujutsu Kaisen', poster: 'https://images.metahub.space/poster/medium/tt12343534/img', releaseInfo: '2020–', imdbRating: '8.5', genres: ['Anime', 'Action', 'Supernatural'] },
  { id: 'tt13616990', type: 'series', name: 'Chainsaw Man', poster: 'https://images.metahub.space/poster/medium/tt13616990/img', releaseInfo: '2022–', imdbRating: '8.4', genres: ['Anime', 'Action', 'Horror'] },
  { id: 'tt0877057', type: 'series', name: 'Death Note', poster: 'https://images.metahub.space/poster/medium/tt0877057/img', releaseInfo: '2006–2007', imdbRating: '8.9', genres: ['Anime', 'Crime', 'Drama'] },
  { id: 'tt0388629', type: 'series', name: 'One Piece', poster: 'https://images.metahub.space/poster/medium/tt0388629/img', releaseInfo: '1999–', imdbRating: '8.9', genres: ['Anime', 'Action', 'Adventure'] },
  { id: 'tt7441658', type: 'series', name: 'Black Clover', poster: 'https://images.metahub.space/poster/medium/tt7441658/img', releaseInfo: '2017–2021', imdbRating: '8.3', genres: ['Anime', 'Action', 'Fantasy'] },
  { id: 'tt13706018', type: 'series', name: 'SPY x FAMILY', poster: 'https://images.metahub.space/poster/medium/tt13706018/img', releaseInfo: '2022–', imdbRating: '8.4', genres: ['Anime', 'Comedy', 'Action'] },
  { id: 'tt11958344', type: 'series', name: 'Bleach: Thousand-Year Blood War', poster: 'https://images.metahub.space/poster/medium/tt11958344/img', releaseInfo: '2022–', imdbRating: '9.0', genres: ['Anime', 'Action', 'Fantasy'] },
];

async function getMXCatalogFromEdge(catalogId: string, mediaType: string): Promise<StremioCatalogResponse | null> {
  let tabId = '7694f56f59238654b3a6303885f9166f'; // Shows tab
  if (catalogId === 'mx_movies' || mediaType === 'movie') {
    tabId = '08f8fce450d1ecf00efa820f611cf57b'; // Movies tab
  }

  const tabUrl = `https://api.mxplayer.in/v1/web/home/tab/${tabId}?device-density=2&platform=com.mxplay.desktop&content-languages=hi,en`;
  try {
    const resp = await fetch(tabUrl, {
      headers: {
        'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36',
        'Referer': 'https://www.mxplayer.in/',
      },
    });
    if (!resp.ok) return null;
    const data = await resp.json() as any;
    const sections = data?.sections || [];
    const metas: StremioMeta[] = [];
    const seen = new Set<string>();

    for (const sec of sections) {
      const secName = (sec.name || sec.title || '').toLowerCase();
      if (catalogId === 'mx_thrillers' && !secName.includes('twist') && !secName.includes('thrill') && !secName.includes('gems')) {
        continue;
      }

      for (const item of (sec.items || [])) {
        if (!item.id || seen.has(item.id)) continue;
        seen.add(item.id);

        let poster = '';
        if (Array.isArray(item.imageInfo)) {
          for (const img of item.imageInfo) {
            if ((img.type === 'portrait_large' || img.type === 'portrait' || (img.url && img.url.includes('2x3'))) && img.url) {
              poster = img.url.startsWith('http') ? img.url : `https://qqcdnpictest.mxplay.com/${img.url.replace(/^\//, '')}`;
              break;
            }
          }
          if (!poster) {
            for (const img of item.imageInfo) {
              if (img.url) {
                poster = img.url.startsWith('http') ? img.url : `https://qqcdnpictest.mxplay.com/${img.url.replace(/^\//, '')}`;
                break;
              }
            }
          }
        }

        const isSeries = item.type === 'tvshow' || item.type === 'series' || catalogId !== 'mx_movies';
        metas.push({
          id: `cnc_${item.id}`,
          type: isSeries ? 'series' : 'movie',
          name: item.title,
          poster: poster || undefined,
          description: item.description || item.title,
        });

        if (metas.length >= 24) break;
      }
      if (metas.length >= 24) break;
    }

    if (metas.length > 0) {
      return { metas };
    }
  } catch (e) {
    // fallback
  }
  return null;
}

/**
 * GET /catalog/:type/:id and /catalog/:type/:id/:extra
 * Stremio catalog listings (Provider feeds, Curated Hubs + Cinemeta & IMDb)
 */
const handleCatalog = async (c: any) => {
  const type = c.req.param('type');
  const rawId = c.req.param('id');
  const id = rawId.replace(/\.json$/, '');
  const rawExtra = c.req.param('extra');
  const extra = rawExtra ? rawExtra.replace(/\.json$/, '') : undefined;
  const origin = new OriginClient(c.env);

  // Curated Anime Hub
  if (id === 'anime') {
    const metas = type === 'movie' ? CURATED_ANIME_MOVIES : CURATED_ANIME_SERIES;
    c.header('Content-Type', 'application/json; charset=utf-8');
    c.header('Access-Control-Allow-Origin', '*');
    c.header('Cache-Control', 'public, max-age=7200');
    return c.json({ metas });
  }

  // Check cache
  const cacheKey = extra ? `cat:v3:${type}:${id}:${extra}` : `cat:v3:${type}:${id}`;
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

  // 1. If MXPlayer catalog, fetch curated shelf directly at edge
  if (['mx_shows', 'mx_thrillers', 'mx_movies', 'mxplayer', 'mx'].includes(id)) {
    const mxCat = await getMXCatalogFromEdge(id, type);
    if (mxCat && mxCat.metas.length > 0) {
      if (c.env.CACHE) {
        c.executionCtx?.waitUntil(
          c.env.CACHE.put(cacheKey, JSON.stringify(mxCat), { expirationTtl: 3600 })
        );
      }
      c.header('Content-Type', 'application/json; charset=utf-8');
      c.header('Access-Control-Allow-Origin', '*');
      c.header('Cache-Control', 'public, max-age=3600');
      return c.json(mxCat);
    }
  }

  // 1b. If provider-specific or curated hub catalog, query origin service directly
  const providerCatalogs = ['netflix', 'prime', 'hotstar', 'nf', 'pv', 'hs', 'anime', 'bollywood', 'korean', 'action'];
  if (providerCatalogs.includes(id)) {
    const catalog = await origin.getCatalog(type, id, extra);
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

    const cinemetaUrl = extra
      ? `https://v3-cinemeta.strem.io/catalog/${type}/${cinemetaCat}/${extra}.json`
      : `https://v3-cinemeta.strem.io/catalog/${type}/${cinemetaCat}.json`;

    const resp = await fetch(cinemetaUrl, {
      headers: {
        'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36',
      },
    });

    if (resp.ok) {
      const data: any = await resp.json();
      if (c.env.CACHE && data.metas && data.metas.length > 0) {
        c.executionCtx?.waitUntil(
          c.env.CACHE.put(cacheKey, JSON.stringify(data), { expirationTtl: 7200 })
        );
      }
      c.header('Content-Type', 'application/json; charset=utf-8');
      c.header('Access-Control-Allow-Origin', '*');
      c.header('Cache-Control', 'public, max-age=7200');
      return c.json(data);
    }
  } catch (err) {
    console.warn('Cinemeta catalog fetch error:', err);
  }

  // 3. Fallback to Origin scraper service
  const catalog = await origin.getCatalog(type, id, extra);
  if (c.env.CACHE && catalog.metas && catalog.metas.length > 0) {
    c.executionCtx?.waitUntil(
      c.env.CACHE.put(cacheKey, JSON.stringify(catalog), { expirationTtl: 3600 })
    );
  }

  c.header('Content-Type', 'application/json; charset=utf-8');
  c.header('Access-Control-Allow-Origin', '*');
  c.header('Cache-Control', 'public, max-age=3600');
  return c.json(catalog);
};

stremioRouter.get('/catalog/:type/:id', handleCatalog);
stremioRouter.get('/catalog/:type/:id/:extra', handleCatalog);

/**
 * GET /meta/:type/:id
 * Stremio metadata endpoint (Origin TMDB enrichment first, fallback to Cinemeta)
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

  // 1. First attempt enriched metadata from Origin backend (TMDB backdrops, trailers, cast, stills)
  try {
    const res = await origin.fetchOrigin(`/meta/${type}/${id}.json`, { method: 'GET' });
    if (res.ok) {
      const bodyText = await res.text();
      let finalBody = bodyText;
      let shouldCache = true;
      try {
        const parsed = JSON.parse(bodyText);
        if (type === 'series' && (!parsed?.meta?.videos || parsed.meta.videos.length === 0)) {
          shouldCache = false;
        } else if (parsed?.meta?.videos && Array.isArray(parsed.meta.videos)) {
          let modified = false;
          for (const v of parsed.meta.videos) {
            if (id.startsWith('cnc_') && v.id && !v.id.startsWith('cnc_') && !v.id.startsWith('tt')) {
              v.id = `cnc_${v.id}`;
              modified = true;
            }
          }
          if (modified) {
            finalBody = JSON.stringify(parsed);
          }
        }
      } catch {
        shouldCache = false;
      }
      if (c.env.CACHE && shouldCache) {
        c.executionCtx?.waitUntil(
          c.env.CACHE.put(cacheKey, finalBody, { expirationTtl: 21600 })
        );
      }
      c.header('Content-Type', 'application/json; charset=utf-8');
      c.header('Access-Control-Allow-Origin', '*');
      c.header('Cache-Control', shouldCache ? 'public, max-age=21600' : 'no-cache');
      return c.newResponse(finalBody, 200);
    }
  } catch (err) {
    console.warn('Origin meta fetch error, trying Cinemeta fallback:', err);
  }

  // 2. Fallback to Cinemeta if origin failed or unavailable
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
      console.warn('Cinemeta meta fallback error:', err);
    }
  }

  return c.json({ meta: null }, 404);
});

/**
 * GET /stream/:type/:id
 * Core stream resolution endpoint
 */
stremioRouter.get('/stream/:type/:id', async (c) => {
  const type = c.req.param('type');
  const rawId = c.req.param('id') || '';
  const decoded = decodeURIComponent(rawId);
  const id = decoded.replace(/\.json$/, '').replace(/%3A/gi, ':');
  const cacheKey = `stream:${type}:${id}`;
  const origin = new OriginClient(c.env);

  let streamsResp: StremioStreamsResponse = { streams: [] };
  let fallbackStreams: StremioStreamsResponse | null = null;

  // 1. Check D1 SQLite stream_cache first
  if (c.env.DB) {
    try {
      const cached = await c.env.DB.prepare(
        'SELECT streams_json, expires_at FROM stream_cache WHERE cache_key = ?'
      ).bind(cacheKey).first<{ streams_json: string; expires_at: number }>();

      if (cached && cached.streams_json) {
        const parsed = JSON.parse(cached.streams_json) as StremioStreamsResponse;
        const hasBrokenMxRelay = parsed.streams?.some(
          s => s.url?.includes('provider=desktop_mx') && s.url?.includes('/v1/hls/')
        );
        if (hasBrokenMxRelay) {
          c.executionCtx?.waitUntil(
            c.env.DB.prepare('DELETE FROM stream_cache WHERE cache_key = ?').bind(cacheKey).run()
          );
        } else if (Array.isArray(parsed.streams) && parsed.streams.length > 0) {
          if (cached.expires_at > Date.now()) {
            streamsResp = parsed;
          } else {
            fallbackStreams = parsed;
          }
        }
      }
    } catch (err) {
      console.warn('D1 cache lookup warning:', err);
    }
  }

  // 2. Fetch fresh streams from Origin scraper service if not in cache
  if (!streamsResp.streams || streamsResp.streams.length === 0) {
    streamsResp = await origin.getStreams(type, id);

    // If origin returned 0 streams, fallback to cached streams if available
    if ((!streamsResp.streams || streamsResp.streams.length === 0) && fallbackStreams && fallbackStreams.streams.length > 0) {
      console.log(`Using fallback cached streams for ${cacheKey}`);
      streamsResp = fallbackStreams;
    }
  }

  // 2.5 Resolve Edge MXPlayer CDN streams if not already present
  const hasMXStream = streamsResp.streams?.some(
    s => s.sourceName?.includes('MXPlayer') || s.name?.includes('MXPlayer') || s.url?.includes('cloudfront.net')
  );

  if (!hasMXStream) {
    let titleForSearch = '';

    // If IMDB ID, query Cinemeta first for canonical clean title
    if (id.startsWith('tt')) {
      try {
        const cmRes = await fetch(`https://v3-cinemeta.strem.io/meta/${type}/${id.split(':')[0]}.json`, {
          headers: {
            'User-Agent': 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36',
            'Accept': 'application/json',
          },
        });
        if (cmRes.ok) {
          const cmData = await cmRes.json() as any;
          if (cmData?.meta?.name) {
            titleForSearch = cmData.meta.name.trim();
          }
        }
      } catch (err) {
        console.warn('[Edge MX] Cinemeta title lookup error:', err);
      }
    }

    // Fallback: extract title from origin stream descriptions
    if (!titleForSearch && streamsResp.streams && streamsResp.streams.length > 0) {
      for (const s of streamsResp.streams) {
        const raw = s.title || s.name || '';
        const lines = raw.split('\n');
        for (const line of lines) {
          const clean = line.replace(/⚡|📱|🛡️|HPrime|\[.*?\]|•|Full HD|HD|SD|Multi-Audio|Direct CDN|Fast Buffer|Data Saver|Mobile Relay|&.*$/gi, '').trim();
          if (clean && clean.length > 2 && !clean.toLowerCase().includes('http') && !/^(1080p|720p|480p|4k|2160p|auto)$/i.test(clean)) {
            titleForSearch = clean.split('•')[0].trim();
            break;
          }
        }
        if (titleForSearch) break;
      }
    }

      console.log(`[Edge MX] Attempting MX resolution for ${id} with title: '${titleForSearch}'`);

    try {
      const edgeMXStreams = await resolveMXEdgeStreams(type, id, titleForSearch);
      if (edgeMXStreams && edgeMXStreams.length > 0) {
        streamsResp.streams = [...edgeMXStreams, ...(streamsResp.streams || [])];
      }
    } catch (mxErr) {
      console.warn('Edge MX stream resolution failed:', mxErr);
    }
  }

      // Cache valid streams in D1 (12 hours) if we got streams and either origin succeeded or we added edge streams
      if (c.env.DB && streamsResp.streams && streamsResp.streams.length > 0 && !fallbackStreams) {
    const expiresAt = Date.now() + (12 * 3600 * 1000);
    const jsonStr = JSON.stringify(streamsResp);
    c.executionCtx?.waitUntil(
      c.env.DB.prepare(`
        INSERT INTO stream_cache (cache_key, media_id, streams_json, created_at, expires_at)
        VALUES (?, ?, ?, ?, ?)
        ON CONFLICT(cache_key) DO UPDATE SET
          streams_json = excluded.streams_json,
          expires_at = excluded.expires_at
      `).bind(cacheKey, id, jsonStr, Date.now(), expiresAt).run()
    );
  }

  // 3. Apply autonomous Bunny CDN relay, IP/server masking, and token security
  const securedStreams = await maskAndAccelerateStreams(streamsResp.streams || []);

  // 4. Enrich provider group and deduplicate streams by URL
  const seenUrls = new Set<string>();
  const uniqueStreams: StremioStream[] = [];
  for (const s of securedStreams) {
    if (s.url && !seenUrls.has(s.url)) {
      seenUrls.add(s.url);

      // Dynamically attach group if missing
      const titleLower = (s.title || '').toLowerCase();
      const nameLower = (s.name || '').toLowerCase();
      const sourceLower = (s.sourceName || '').toLowerCase();

      let group = s.group || s.behaviorHints?.group;
      if (!group) {
        if (sourceLower.includes('mxplayer') || nameLower.includes('mx player') || titleLower.includes('mx player')) {
          group = 'HPrime [MX Player]';
        } else if (nameLower.includes('[prime]') || titleLower.includes('[prime]') || sourceLower.includes('prime')) {
          group = 'HPrime [Prime Video]';
        } else if (nameLower.includes('[netflix]') || titleLower.includes('[netflix]') || sourceLower.includes('netflix')) {
          group = 'HPrime [Netflix]';
        } else if (nameLower.includes('[hotstar]') || titleLower.includes('[hotstar]') || sourceLower.includes('hotstar')) {
          group = 'HPrime [Hotstar]';
        } else {
          group = 'HPrime [CNCVerse]';
        }
      }

      s.group = group;
      if (s.behaviorHints) {
        s.behaviorHints.group = group;
      } else {
        s.behaviorHints = { group };
      }

      uniqueStreams.push(s);
    }
  }

  c.header('Content-Type', 'application/json; charset=utf-8');
  c.header('Access-Control-Allow-Origin', '*');
  if (uniqueStreams.length > 0) {
    c.header('Cache-Control', 'public, max-age=600');
  } else {
    c.header('Cache-Control', 'no-cache, no-store, must-revalidate');
  }
  return c.json({ streams: uniqueStreams });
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

/**
 * GET /collections.json and /nuvio/collections.json
 * Nuvio home collections protocol
 */
const handleCollections = async (c: any) => {
  const origin = new OriginClient(c.env);
  try {
    const res = await origin.fetchOrigin('/collections.json', { method: 'GET' });
    if (res.ok) {
      const bodyText = await res.text();
      c.header('Content-Type', 'application/json; charset=utf-8');
      c.header('Access-Control-Allow-Origin', '*');
      c.header('Cache-Control', 'public, max-age=3600');
      return c.newResponse(bodyText, 200);
    }
  } catch (err) {
    console.warn('Origin collections fetch error, using fallback:', err);
  }

  const addonId = 'xyz.hprime.cncverse';
  const fallbackCollections = [
    {
      id: 'collection-hprime-streaming',
      title: 'Streaming Services',
      pinToTop: true,
      showAllTab: true,
      focusGlowEnabled: true,
      viewMode: 'FOLLOW_LAYOUT',
      folders: [
        {
          id: 'folder-netflix',
          title: 'Netflix',
          tileShape: 'LANDSCAPE',
          coverImageUrl: 'https://nuvioapp.space/uploads/covers/0696cf9a-3612-4d9b-bb65-72c6c5a060ba.gif',
          catalogSources: [
            { addonId, catalogId: 'netflix', type: 'movie' },
            { addonId, catalogId: 'netflix', type: 'series' },
          ],
        },
        {
          id: 'folder-prime',
          title: 'Prime Video',
          tileShape: 'LANDSCAPE',
          coverImageUrl: 'https://media1.tenor.com/m/T7L_NCdPIvAAAAAC/prime-video.gif',
          catalogSources: [
            { addonId, catalogId: 'prime', type: 'movie' },
            { addonId, catalogId: 'prime', type: 'series' },
          ],
        },
        {
          id: 'folder-disney',
          title: 'Disney+ Hotstar',
          tileShape: 'LANDSCAPE',
          coverImageUrl: 'https://nuvioapp.space/uploads/covers/d18e4e34-ec05-4cee-87d0-586cd83779d9.gif',
          catalogSources: [
            { addonId, catalogId: 'hotstar', type: 'movie' },
            { addonId, catalogId: 'hotstar', type: 'series' },
          ],
        },
      ],
    },
    {
      id: 'collection-hprime-curated',
      title: 'Curated Hubs',
      pinToTop: false,
      showAllTab: true,
      focusGlowEnabled: true,
      viewMode: 'FOLLOW_LAYOUT',
      folders: [
        {
          id: 'folder-anime',
          title: 'Anime Universe',
          tileShape: 'LANDSCAPE',
          coverImageUrl: 'https://media1.tenor.com/m/v26a31c5r1wAAAAC/anime-aesthetic.gif',
          catalogSources: [
            { addonId, catalogId: 'anime', type: 'movie' },
            { addonId, catalogId: 'anime', type: 'series' },
          ],
        },
        {
          id: 'folder-bollywood',
          title: 'Bollywood Cinema',
          tileShape: 'LANDSCAPE',
          coverImageUrl: 'https://media1.tenor.com/m/o6o2gK8d578AAAAC/bollywood.gif',
          catalogSources: [
            { addonId, catalogId: 'bollywood', type: 'movie' },
            { addonId, catalogId: 'bollywood', type: 'series' },
          ],
        },
        {
          id: 'folder-korean',
          title: 'K-Drama World',
          tileShape: 'LANDSCAPE',
          coverImageUrl: 'https://media1.tenor.com/m/kS5T24j2YioAAAAC/kdrama.gif',
          catalogSources: [
            { addonId, catalogId: 'korean', type: 'movie' },
            { addonId, catalogId: 'korean', type: 'series' },
          ],
        },
        {
          id: 'folder-action',
          title: 'Action Blockbusters',
          tileShape: 'LANDSCAPE',
          coverImageUrl: 'https://media1.tenor.com/m/f2eYmB9Yj-AAAAAC/action.gif',
          catalogSources: [
            { addonId, catalogId: 'action', type: 'movie' },
            { addonId, catalogId: 'action', type: 'series' },
          ],
        },
      ],
    },
  ];

  c.header('Content-Type', 'application/json; charset=utf-8');
  c.header('Access-Control-Allow-Origin', '*');
  c.header('Cache-Control', 'public, max-age=3600');
  return c.json(fallbackCollections);
};

stremioRouter.get('/collections.json', handleCollections);
stremioRouter.get('/nuvio/collections.json', handleCollections);
