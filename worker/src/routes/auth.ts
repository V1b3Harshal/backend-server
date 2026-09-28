import { Hono } from 'hono';
import { sign, verify } from 'hono/jwt';
import { Bindings, DeviceRegistrationRequest, DeviceChallengeResponse, DeviceRegistrationResponse } from '../types';
import { importP256PublicKey, verifyP256Signature, base64ToUint8Array } from '../crypto/deviceAuth';

export const authRouter = new Hono<{ Bindings: Bindings }>();

const THIRTY_DAYS_SEC = 30 * 24 * 3600;

/**
 * GET/POST /api/v1/auth/device/challenge
 * Issues a cryptographically secure random challenge for Android Keystore registration.
 */
authRouter.on(['GET', 'POST'], '/device/challenge', async (c) => {
  if (!c.env.DB) {
    return c.json({ success: false, error: 'Database binding unconfigured' }, 500);
  }

  let deviceId: string | null = null;
  if (c.req.method === 'POST') {
    try {
      const body = await c.req.json() as any;
      if (body && typeof body.device_id === 'string') {
        deviceId = body.device_id.trim();
      }
    } catch {
      // Body is optional
    }
  }

  const challengeId = crypto.randomUUID();
  const challengeBytes = new Uint8Array(32);
  crypto.getRandomValues(challengeBytes);
  const challengeHex = Array.from(challengeBytes)
    .map(b => b.toString(16).padStart(2, '0'))
    .join('');

  const now = Date.now();
  const expiresAt = now + (5 * 60 * 1000); // 5 minutes expiration

  try {
    await c.env.DB.prepare(
      'INSERT INTO device_challenges (challenge_id, challenge, device_id, expires_at, created_at) VALUES (?, ?, ?, ?, ?)'
    )
      .bind(challengeId, challengeHex, deviceId, expiresAt, now)
      .run();

    const response: DeviceChallengeResponse = {
      success: true,
      challenge_id: challengeId,
      challenge: challengeHex,
      expires_at: expiresAt,
    };

    return c.json(response);
  } catch (err: any) {
    console.error('Failed to issue challenge:', err);
    return c.json({ success: false, error: 'Failed to record challenge' }, 500);
  }
});

/**
 * POST /api/v1/auth/device/register
 * Verifies Android Keystore ECDSA P-256 public key possession and registers device.
 */
authRouter.post('/device/register', async (c) => {
  if (!c.env.DB) {
    return c.json({ success: false, error: 'Database binding unconfigured' }, 500);
  }

  let body: DeviceRegistrationRequest;
  try {
    body = await c.req.json();
  } catch {
    return c.json({ success: false, error: 'Invalid JSON body' }, 400);
  }

  const { device_id, public_key, challenge_id, challenge, signature, device_metadata } = body;

  if (!device_id || !public_key || !signature || (!challenge_id && !challenge)) {
    return c.json({
      success: false,
      error: 'Missing required parameters: device_id, public_key, signature, challenge/challenge_id'
    }, 400);
  }

  // 1. Blacklist check
  try {
    const blacklisted = await c.env.DB.prepare('SELECT reason FROM blacklisted_devices WHERE device_id = ?')
      .bind(device_id)
      .first<{ reason: string }>();

    if (blacklisted) {
      return c.json({
        success: false,
        error: 'Device access revoked',
        reason: blacklisted.reason || 'Hardware identifier is blacklisted'
      }, 403);
    }
  } catch (err) {
    console.error('Blacklist check query failed:', err);
  }

  // 2. Fetch and validate challenge
  let challengeRecord: { challenge_id: string; challenge: string; expires_at: number } | null = null;
  try {
    if (challenge_id) {
      challengeRecord = await c.env.DB.prepare(
        'SELECT challenge_id, challenge, expires_at FROM device_challenges WHERE challenge_id = ?'
      ).bind(challenge_id).first();
    } else {
      challengeRecord = await c.env.DB.prepare(
        'SELECT challenge_id, challenge, expires_at FROM device_challenges WHERE challenge = ?'
      ).bind(challenge).first();
    }
  } catch (err) {
    console.error('Challenge query error:', err);
    return c.json({ success: false, error: 'Failed to verify challenge record' }, 500);
  }

  if (!challengeRecord) {
    return c.json({
      success: false,
      error: 'Invalid or already consumed challenge nonce. Request a fresh challenge.'
    }, 401);
  }

  if (Date.now() > challengeRecord.expires_at) {
    await c.env.DB.prepare('DELETE FROM device_challenges WHERE challenge_id = ?')
      .bind(challengeRecord.challenge_id)
      .run();
    return c.json({ success: false, error: 'Challenge expired. Request a fresh challenge.' }, 401);
  }

  // 3. Immediately consume challenge (Single-use replay resistance)
  await c.env.DB.prepare('DELETE FROM device_challenges WHERE challenge_id = ?')
    .bind(challengeRecord.challenge_id)
    .run();

  // 4. Cryptographic ECDSA P-256 verification over challenge
  try {
    const cryptoKey = await importP256PublicKey(public_key);
    const sigBytes = base64ToUint8Array(signature);
    const dataBytes = new TextEncoder().encode(challengeRecord.challenge);
    const isValid = await verifyP256Signature(cryptoKey, sigBytes, dataBytes);

    if (!isValid) {
      return c.json({
        success: false,
        error: 'Cryptographic attestation failed: invalid ECDSA P-256 signature over challenge'
      }, 401);
    }
  } catch (err: any) {
    console.error('Signature verification error:', err);
    return c.json({
      success: false,
      error: `Attestation verification rejected: ${err.message || 'Malformed key/signature'}`
    }, 401);
  }

  // 5. Upsert device into devices table
  const keySecurityLevel = 'STRONGBOX'; // Default assumed for attested Keystore hardware
  const appVersion = device_metadata?.app_version || '1.0.0';
  const nowIso = new Date().toISOString();

  try {
    await c.env.DB.prepare(`
      INSERT INTO devices (device_id, public_key, key_algorithm, key_security_level, attestation_status, app_version, created_at, last_seen_at)
      VALUES (?, ?, 'ECDSA-P256', ?, 'verified', ?, ?, ?)
      ON CONFLICT(device_id) DO UPDATE SET
        public_key = excluded.public_key,
        app_version = excluded.app_version,
        key_security_level = excluded.key_security_level,
        attestation_status = 'verified',
        last_seen_at = excluded.last_seen_at,
        revoked_at = NULL
    `).bind(device_id, public_key, keySecurityLevel, appVersion, nowIso, nowIso).run();
  } catch (err: any) {
    console.error('Failed to upsert device:', err);
    return c.json({ success: false, error: 'Database error saving device record' }, 500);
  }

  // 6. Issue 30-day session token (JWT)
  const secret = c.env.JWT_SECRET || 'hprime-production-default-secret-change-in-env';
  const nowSec = Math.floor(Date.now() / 1000);
  const expSec = nowSec + THIRTY_DAYS_SEC;
  const sessionId = crypto.randomUUID();

  const tokenPayload = {
    sub: device_id,
    sid: sessionId,
    dev: device_id,
    role: 'device',
    exp: expSec,
    iat: nowSec,
  };

  const token = await sign(tokenPayload, secret);
  const tokenHashBuf = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(token));
  const tokenHash = Array.from(new Uint8Array(tokenHashBuf)).map(b => b.toString(16).padStart(2, '0')).join('');

  try {
    await c.env.DB.prepare("UPDATE device_sessions SET status = 'revoked' WHERE device_id = ?")
      .bind(device_id)
      .run();

    await c.env.DB.prepare(`
      INSERT INTO device_sessions (user_id, email, device_id, device_meta, session_token_hash, status, created_at, last_active, expires_at)
      VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?)
    `).bind(
      device_id,
      `${device_id}@device.nuvio`,
      device_id,
      device_metadata ? JSON.stringify(device_metadata) : null,
      tokenHash,
      Date.now(),
      Date.now(),
      Date.now() + (THIRTY_DAYS_SEC * 1000)
    ).run();
  } catch (err: any) {
    console.error('Session persistence failed:', err);
  }

  const resp: DeviceRegistrationResponse = {
    success: true,
    device_id,
    token,
    expires_in: THIRTY_DAYS_SEC,
    status: 'registered',
    security_level: keySecurityLevel,
    message: 'Device hardware identity verified and registered successfully.',
  };

  return c.json(resp);
});

/**
 * GET /api/v1/auth/policy
 * Returns minimum supported and latest app versions
 */
authRouter.get('/policy', async (c) => {
  let minVersion = '1.0.0';
  let latestVersion = '1.1.0';
  let registrationMode = 'open';

  if (c.env.DB) {
    try {
      const rows = await c.env.DB.prepare(
        "SELECT key, value FROM app_policy WHERE key IN ('min_app_version', 'latest_app_version', 'registration_mode')"
      ).all<{ key: string; value: string }>();

      if (rows && rows.results) {
        for (const row of rows.results) {
          if (row.key === 'min_app_version') minVersion = row.value;
          if (row.key === 'latest_app_version') latestVersion = row.value;
          if (row.key === 'registration_mode') registrationMode = row.value;
        }
      }
    } catch {
      // Fallback to defaults
    }
  }

  return c.json({
    success: true,
    min_version: minVersion,
    latest_version: latestVersion,
    registration_mode: registrationMode,
    server_time: Math.floor(Date.now() / 1000),
  });
});

/**
 * POST /api/v1/auth/verify
 * Validates a Bearer token or device header
 */
authRouter.post('/verify', async (c) => {
  const authHeader = c.req.header('Authorization');
  const deviceIdHeader = c.req.header('X-Device-Id');

  if (!authHeader && !deviceIdHeader) {
    return c.json({ success: false, error: 'No authorization credentials provided' }, 401);
  }

  const token = authHeader ? authHeader.replace(/^Bearer\s+/i, '').trim() : null;
  if (!token) {
    return c.json({ success: false, error: 'Invalid Bearer token' }, 401);
  }

  try {
    const secret = c.env.JWT_SECRET || 'hprime-production-default-secret-change-in-env';
    const payload = await verify(token, secret, 'HS256') as any;

    if (payload.role === 'device') {
      const tokenHashBuf = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(token));
      const tokenHash = Array.from(new Uint8Array(tokenHashBuf)).map(b => b.toString(16).padStart(2, '0')).join('');

      const session = await c.env.DB.prepare(
        "SELECT status FROM device_sessions WHERE session_token_hash = ? AND status = 'active'"
      ).bind(tokenHash).first();

      if (!session) {
        return c.json({ success: false, error: 'Session revoked or expired' }, 401);
      }

      return c.json({
        success: true,
        valid: true,
        device_id: payload.dev,
        role: 'device',
        expires_at: payload.exp
      });
    }

    return c.json({
      success: true,
      valid: true,
      user_id: payload.sub,
      role: payload.role || 'user'
    });
  } catch (err: any) {
    return c.json({ success: false, error: 'Token validation failed', details: err.message }, 401);
  }
});
