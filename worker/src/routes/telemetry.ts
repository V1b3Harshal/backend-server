import { Hono } from 'hono';
import { Bindings } from '../types';

export const telemetryRouter = new Hono<{ Bindings: Bindings }>();

// POST /api/v1/telemetry/error - Report playback and streaming errors from client
telemetryRouter.post('/error', async (c) => {
  try {
    const body = await c.req.json();
    const {
      media_id,
      media_title,
      provider,
      stream_url,
      error_code,
      error_message,
      error_cause,
      player_engine,
      device_info,
    } = body;

    const ip = c.req.header('cf-connecting-ip') || 'unknown';
    const country = c.req.header('cf-ipcountry') || 'unknown';
    const userAgent = c.req.header('user-agent') || 'unknown';
    const timestamp = new Date().toISOString();

    const errorRecord = {
      timestamp,
      ip,
      country,
      userAgent,
      media_id,
      media_title,
      provider,
      stream_url,
      error_code,
      error_message,
      error_cause,
      player_engine,
      device_info,
    };

    console.error(`[STREAM_ERROR] [${country}] [${provider || 'unknown'}] [${media_id || 'unknown'}]:`, JSON.stringify(errorRecord));

    // Persist in D1 database if bound
    if (c.env.DB) {
      try {
        await c.env.DB.prepare(
          `INSERT INTO app_metrics (device_id, event_type, event_data)
           VALUES (?, ?, ?)`
        ).bind(
          body.device_id || 'anonymous',
          'playback_error',
          JSON.stringify(errorRecord)
        ).run();
      } catch (dbErr) {
        console.error('Failed to persist error into D1 app_metrics:', dbErr);
      }
    }

    return c.json({ success: true, logged: true });
  } catch (err: any) {
    console.error('Error in /api/v1/telemetry/error handler:', err);
    return c.json({ success: false, error: err?.message || 'Invalid payload' }, 400);
  }
});

// GET /api/v1/telemetry/errors - Inspect recent errors (for debugging & monitoring)
telemetryRouter.get('/errors', async (c) => {
  if (!c.env.DB) {
    return c.json({ success: false, error: 'Database binding not configured' }, 500);
  }

  try {
    const limit = Math.min(Number(c.req.query('limit')) || 50, 100);
    const rows = await c.env.DB.prepare(
      `SELECT id, device_id, event_type, event_data, created_at
       FROM app_metrics
       WHERE event_type = 'playback_error'
       ORDER BY id DESC
       LIMIT ?`
    ).bind(limit).all();

    const items = (rows?.results || []).map((row: any) => {
      let parsedData = null;
      try {
        parsedData = JSON.parse(row.event_data);
      } catch {
        parsedData = row.event_data;
      }
      return {
        id: row.id,
        device_id: row.device_id,
        created_at: row.created_at,
        data: parsedData,
      };
    });

    return c.json({ success: true, count: items.length, errors: items });
  } catch (err: any) {
    return c.json({ success: false, error: err?.message || 'Database query failed' }, 500);
  }
});
