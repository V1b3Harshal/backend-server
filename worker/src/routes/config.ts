import { Hono } from 'hono';
import { Bindings } from '../types';

export const configRouter = new Hono<{ Bindings: Bindings }>();

export interface AppRemoteConfig {
  status: string;
  min_version: string;
  latest_version: string;
  cdn_edge_host: string;
  announcement: {
    id: string;
    visible: boolean;
    title: string;
    message: string;
    type: 'info' | 'warning' | 'alert';
    action_url?: string | null;
  };
  features: {
    enable_hero_trailers: boolean;
    auto_play_next_episode: boolean;
    fast_buffer_ms: number;
    stream_health_check: boolean;
  };
}

export interface SduiShelf {
  id: string;
  title: string;
  catalog_id: string;
  type: string;
  style: 'PORTRAIT' | 'LANDSCAPE';
  enabled: boolean;
}

export interface SduiHomeFeed {
  version: number;
  announcement_card?: {
    visible: boolean;
    headline: string;
    body: string;
    action: string;
    catalog_id?: string;
    image_url?: string;
  } | null;
  shelves: SduiShelf[];
}

const DEFAULT_CONFIG: AppRemoteConfig = {
  status: 'active',
  min_version: '1.0.0',
  latest_version: '2.0.0',
  cdn_edge_host: 'uncanny-stream.b-cdn.net',
  announcement: {
    id: 'hprime_welcome_01',
    visible: false,
    title: 'HPrime AMOLED Streaming',
    message: 'Welcome to HPrime! Ultra-fast 4K Edge Streaming is active.',
    type: 'info',
    action_url: null,
  },
  features: {
    enable_hero_trailers: true,
    auto_play_next_episode: true,
    fast_buffer_ms: 20000,
    stream_health_check: true,
  },
};

const DEFAULT_HOME_FEED: SduiHomeFeed = {
  version: 1,
  announcement_card: {
    visible: false,
    headline: 'Featured Premiere',
    body: 'Watch trending movies and anime series in 1080p Full HD.',
    action: 'open_catalog',
    catalog_id: 'top',
  },
  shelves: [
    {
      id: 'shelf_popular_movies',
      title: 'Popular Movies',
      catalog_id: 'top',
      type: 'movie',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_popular_series',
      title: 'Popular Series',
      catalog_id: 'top',
      type: 'series',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_netflix_movies',
      title: 'Netflix Movies',
      catalog_id: 'netflix',
      type: 'movie',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_netflix_series',
      title: 'Netflix Series',
      catalog_id: 'netflix',
      type: 'series',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_prime_movies',
      title: 'Prime Video Movies',
      catalog_id: 'prime',
      type: 'movie',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_mx_series',
      title: 'MX Originals & Web Series',
      catalog_id: 'mx_shows',
      type: 'series',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_mx_thrillers',
      title: 'MX Crime & Thrillers',
      catalog_id: 'mx_thrillers',
      type: 'series',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_mx_movies',
      title: 'MX Bollywood Hits',
      catalog_id: 'mx_movies',
      type: 'movie',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_korean_asian',
      title: 'K-Drama & Asian Wave',
      catalog_id: 'korean',
      type: 'series',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_anime_series',
      title: 'Anime Hub',
      catalog_id: 'anime',
      type: 'series',
      style: 'PORTRAIT',
      enabled: true,
    },
    {
      id: 'shelf_hotstar',
      title: 'Hotstar & Disney Hits',
      catalog_id: 'hotstar',
      type: 'movie',
      style: 'PORTRAIT',
      enabled: true,
    },
  ],
};

// GET /api/v1/config - dynamic feature flags, announcement, and version policy
configRouter.get('/config', async (c) => {
  let config = { ...DEFAULT_CONFIG };

  if (c.env.DB) {
    try {
      const row = await c.env.DB.prepare(
        "SELECT value FROM app_policy WHERE key = 'app_remote_config'"
      ).first<{ value: string }>();

      if (row && row.value) {
        config = { ...config, ...JSON.parse(row.value) };
      }
    } catch {
      // Fallback to DEFAULT_CONFIG
    }
  }

  c.header('Cache-Control', 'public, max-age=60');
  return c.json({ success: true, ...config });
});

// GET /api/v1/feed/home - Server-Driven UI layout of home screen
configRouter.get('/feed/home', async (c) => {
  let feed = { ...DEFAULT_HOME_FEED };

  if (c.env.DB) {
    try {
      const row = await c.env.DB.prepare(
        "SELECT value FROM app_policy WHERE key = 'home_sdui_feed'"
      ).first<{ value: string }>();

      if (row && row.value) {
        feed = { ...feed, ...JSON.parse(row.value) };
      }
    } catch {
      // Fallback to DEFAULT_HOME_FEED
    }
  }

  c.header('Cache-Control', 'public, max-age=120');
  return c.json({ success: true, feed });
});

// POST /api/v1/config - Admin update remote config in D1
configRouter.post('/config', async (c) => {
  const adminKey = c.req.header('x-admin-key');
  const expectedKey = (c.env as any).ADMIN_KEY || 'hprime-secret-key';
  if (!adminKey || adminKey !== expectedKey) {
    return c.json({ success: false, error: 'Unauthorized' }, 401);
  }

  try {
    const body = await c.req.json();
    if (c.env.DB) {
      await c.env.DB.prepare(
        "INSERT INTO app_policy (key, value, updated_at) VALUES ('app_remote_config', ?, CURRENT_TIMESTAMP) ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at"
      ).bind(JSON.stringify(body)).run();
    }
    return c.json({ success: true, message: 'Config updated' });
  } catch (err: any) {
    return c.json({ success: false, error: err.message }, 500);
  }
});

// POST /api/v1/feed/home - Admin update SDUI home feed in D1
configRouter.post('/feed/home', async (c) => {
  const adminKey = c.req.header('x-admin-key');
  const expectedKey = (c.env as any).ADMIN_KEY || 'hprime-secret-key';
  if (!adminKey || adminKey !== expectedKey) {
    return c.json({ success: false, error: 'Unauthorized' }, 401);
  }

  try {
    const body = await c.req.json();
    if (c.env.DB) {
      await c.env.DB.prepare(
        "INSERT INTO app_policy (key, value, updated_at) VALUES ('home_sdui_feed', ?, CURRENT_TIMESTAMP) ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at"
      ).bind(JSON.stringify(body)).run();
    }
    return c.json({ success: true, message: 'Home feed updated' });
  } catch (err: any) {
    return c.json({ success: false, error: err.message }, 500);
  }
});

