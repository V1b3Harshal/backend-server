import { Hono } from 'hono';
import { verify } from 'hono/jwt';
import { Bindings, WatchProgressPayload } from '../types';

export const syncRouter = new Hono<{ Bindings: Bindings }>();

/**
 * Helper to extract caller identity (device_id or user_id)
 */
async function getCallerIdentity(c: any): Promise<string | null> {
  const deviceIdHeader = c.req.header('X-Device-Id');
  const authHeader = c.req.header('Authorization');

  if (authHeader) {
    const token = authHeader.replace(/^Bearer\s+/i, '').trim();
    if (token) {
      try {
        const secret = c.env.JWT_SECRET || 'hprime-production-default-secret-change-in-env';
        const payload = await verify(token, secret, 'HS256') as any;
        return payload.dev || payload.sub || payload.user_id || null;
      } catch {
        // Fall back to device header if present
      }
    }
  }

  if (deviceIdHeader && deviceIdHeader.trim().length > 0) {
    return deviceIdHeader.trim();
  }

  return null;
}

/**
 * POST /api/v1/sync/progress
 * Synchronizes playback position for a movie or TV show episode
 */
syncRouter.post('/progress', async (c) => {
  if (!c.env.DB) {
    return c.json({ success: false, error: 'Database binding unconfigured' }, 500);
  }

  const identity = await getCallerIdentity(c);
  if (!identity) {
    return c.json({ success: false, error: 'Unauthorized: Missing device identity or bearer token' }, 401);
  }

  let body: WatchProgressPayload;
  try {
    body = await c.req.json();
  } catch {
    return c.json({ success: false, error: 'Invalid JSON body' }, 400);
  }

  const { media_id, media_type = 'movie', season = null, episode = null, position_seconds, duration_seconds, completed = false } = body;

  if (!media_id || position_seconds === undefined || duration_seconds === undefined) {
    return c.json({ success: false, error: 'Missing required fields: media_id, position_seconds, duration_seconds' }, 400);
  }

  const now = Date.now();

  try {
    await c.env.DB.prepare(`
      INSERT INTO watch_progress (user_id, media_id, media_type, season, episode, position_seconds, duration_seconds, completed, updated_at)
      VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
      ON CONFLICT(user_id, media_id, season, episode) DO UPDATE SET
        position_seconds = excluded.position_seconds,
        duration_seconds = excluded.duration_seconds,
        completed = excluded.completed,
        updated_at = excluded.updated_at
    `).bind(
      identity,
      media_id,
      media_type,
      season,
      episode,
      position_seconds,
      duration_seconds,
      completed ? 1 : 0,
      now
    ).run();

    return c.json({
      success: true,
      media_id,
      position_seconds,
      duration_seconds,
      completed,
      updated_at: now
    });
  } catch (err: any) {
    console.error('Failed to sync watch progress:', err);
    return c.json({ success: false, error: 'Database error saving progress' }, 500);
  }
});

/**
 * GET /api/v1/sync/progress
 * Retrieves watch progress for specific media item or entire history
 */
syncRouter.get('/progress', async (c) => {
  if (!c.env.DB) {
    return c.json({ success: false, error: 'Database binding unconfigured' }, 500);
  }

  const identity = await getCallerIdentity(c);
  if (!identity) {
    return c.json({ success: false, error: 'Unauthorized: Missing device identity or bearer token' }, 401);
  }

  const mediaId = c.req.query('media_id');
  const season = c.req.query('season');
  const episode = c.req.query('episode');

  try {
    if (mediaId) {
      let query = 'SELECT * FROM watch_progress WHERE user_id = ? AND media_id = ?';
      const params: any[] = [identity, mediaId];

      if (season !== undefined && episode !== undefined) {
        query += ' AND season = ? AND episode = ?';
        params.push(parseInt(season, 10), parseInt(episode, 10));
      }

      const row = await c.env.DB.prepare(query).bind(...params).first();

      if (!row) {
        return c.json({
          success: true,
          media_id: mediaId,
          position_seconds: 0,
          duration_seconds: 0,
          completed: false,
          updated_at: 0
        });
      }

      return c.json(row);
    }

    // Return recent progress list (up to 50 items)
    const rows = await c.env.DB.prepare(
      'SELECT * FROM watch_progress WHERE user_id = ? ORDER BY updated_at DESC LIMIT 50'
    ).bind(identity).all();

    return c.json({
      success: true,
      progress: rows.results || []
    });
  } catch (err: any) {
    console.error('Failed to fetch watch progress:', err);
    return c.json({ success: false, error: 'Database query failed' }, 500);
  }
});
