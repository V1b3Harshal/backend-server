import { DatabaseSync } from 'node:sqlite';
import * as fs from 'node:fs';
import * as crypto from 'node:crypto';
import app from '../src/index';

function createMockD1(): any {
  const db = new DatabaseSync(':memory:');
  const schemaSql = fs.readFileSync('/home/dragon/Desktop/cncverse-service/worker/schema.sql', 'utf-8');
  db.exec(schemaSql);

  const createPreparedStatement = (query: string, boundParams: any[] = []): any => {
    return {
      bind(...params: any[]) {
        return createPreparedStatement(query, params);
      },
      async first<T = unknown>(colName?: string): Promise<T | null> {
        try {
          const stmt = db.prepare(query);
          const row = stmt.get(...boundParams) as any;
          if (!row) return null;
          if (colName) return row[colName] ?? null;
          return row as T;
        } catch (err) {
          console.error('first() error:', err, 'SQL:', query, 'params:', boundParams);
          throw err;
        }
      },
      async all<T = unknown>(): Promise<{ results: T[]; success: boolean }> {
        try {
          const stmt = db.prepare(query);
          const rows = stmt.all(...boundParams) as T[];
          return { results: rows, success: true };
        } catch (err) {
          console.error('all() error:', err, 'SQL:', query, 'params:', boundParams);
          throw err;
        }
      },
      async run(): Promise<{ success: boolean; meta: any }> {
        try {
          const stmt = db.prepare(query);
          const info = stmt.run(...boundParams);
          return { success: true, meta: { changes: (info as any).changes } };
        } catch (err) {
          console.error('run() error:', err, 'SQL:', query, 'params:', boundParams);
          throw err;
        }
      }
    };
  };

  return {
    prepare(query: string) {
      return createPreparedStatement(query);
    },
    async batch(statements: any[]) {
      const results = [];
      for (const stmt of statements) {
        results.push(await stmt.run());
      }
      return results;
    },
    async exec(query: string) {
      db.exec(query);
      return { count: 0, duration: 0 };
    }
  };
}

function createMockKV(): any {
  const store = new Map<string, string>();
  return {
    async get(key: string): Promise<string | null> {
      return store.get(key) ?? null;
    },
    async put(key: string, value: string): Promise<void> {
      store.set(key, value);
    },
    async delete(key: string): Promise<void> {
      store.delete(key);
    }
  };
}

async function request(path: string, init: RequestInit = {}, env: any) {
  const url = 'https://edge.hprime.xyz' + path;
  return await app.fetch(new Request(url, init), env, {
    waitUntil: (p: Promise<any>) => {},
    passThroughOnException: () => {}
  } as any);
}

async function runTests() {
  console.log('================================================================');
  console.log(' Starting HPrime Edge Worker Unified Integration Test Suite ');
  console.log('================================================================');
  let passed = 0;
  let failed = 0;

  const mockD1 = createMockD1();
  const mockKV = createMockKV();
  const env: any = {
    DB: mockD1,
    CACHE: mockKV,
    JWT_SECRET: 'test-secure-jwt-signing-key-for-hprime-unit-tests',
    RENDER_BACKEND_URL: 'https://backend-server-b3uo.onrender.com',
    CF_ORIGIN_SECRET: 'test-secret-origin-key',
    DEVICE_REGISTRATION_POLICY: 'open'
  };

  function assert(condition: boolean, message: string) {
    if (condition) {
      console.log(`  ✓ ${message}`);
      passed++;
    } else {
      console.error(`  ✗ FAIL: ${message}`);
      failed++;
    }
  }

  // --- Test Suite 1: Stremio Manifest Endpoints ---
  console.log('\n[Suite 1: Stremio Addon Protocol Manifest]');
  {
    const res1 = await request('/manifest.json', { method: 'GET' }, env);
    assert(res1.status === 200, 'GET /manifest.json returns HTTP 200');
    const manifest1 = await res1.json() as any;
    assert(manifest1.id === 'xyz.hprime.stream', 'Manifest ID is xyz.hprime.stream');
    assert(manifest1.name === 'HPrime Stream Hub', 'Manifest Name is HPrime Stream Hub');
    assert(Array.isArray(manifest1.resources), 'Manifest defines resources array');
    assert(manifest1.resources.includes('stream'), 'Manifest includes stream resource');
    assert(manifest1.resources.includes('catalog'), 'Manifest includes catalog resource');

    const res2 = await request('/stremio/manifest.json', { method: 'GET' }, env);
    assert(res2.status === 200, 'GET /stremio/manifest.json returns HTTP 200');
    const manifest2 = await res2.json() as any;
    assert(manifest2.id === manifest1.id, 'Prefixed Stremio manifest matches root manifest');
  }

  // --- Test Suite 2: Device Challenge Handshake ---
  console.log('\n[Suite 2: Android Keystore Device Challenge Nonce]');
  const testDeviceId = 'android-keystore-device-uuid-101';
  let issuedChallengeId = '';
  let issuedChallengeHex = '';
  {
    const res = await request('/api/v1/auth/device/challenge', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ device_id: testDeviceId })
    }, env);

    assert(res.status === 200, 'POST /api/v1/auth/device/challenge returns HTTP 200');
    const body = await res.json() as any;
    assert(typeof body.challenge === 'string' && body.challenge.length === 64, 'Generated 32-byte (64 hex char) challenge nonce');
    assert(typeof body.challenge_id === 'string', 'Returned challenge UUID');
    assert(typeof body.expires_at === 'number', 'Challenge contains expiration timestamp');
    issuedChallengeId = body.challenge_id;
    issuedChallengeHex = body.challenge;

    const resGet = await request('/api/v1/auth/device/challenge', { method: 'GET' }, env);
    assert(resGet.status === 200, 'GET /api/v1/auth/device/challenge also succeeds');
  }

  // --- Test Suite 3: ECDSA P-256 Attestation & Registration ---
  console.log('\n[Suite 3: Hardware Attestation Proof-of-Possession & Registration]');
  // Simulate Android Keystore EC P-256 hardware keypair
  const keyPair = crypto.generateKeyPairSync('ec', { namedCurve: 'prime256v1' });
  const publicKeyDer = keyPair.publicKey.export({ type: 'spki', format: 'der' });
  const publicKeyBase64 = publicKeyDer.toString('base64');

  // Sign the challenge nonce using the private key
  const signer = crypto.createSign('SHA256');
  signer.update(issuedChallengeHex);
  const signatureDer = signer.sign(keyPair.privateKey);
  const signatureBase64 = signatureDer.toString('base64');

  let sessionToken = '';
  {
    const res = await request('/api/v1/auth/device/register', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        device_id: testDeviceId,
        public_key: publicKeyBase64,
        challenge_id: issuedChallengeId,
        challenge: issuedChallengeHex,
        signature: signatureBase64,
        device_metadata: {
          brand: 'Samsung',
          model: 'Galaxy S24 Ultra',
          os_version: 34,
          app_version: '1.0.0'
        }
      })
    }, env);

    assert(res.status === 200, 'POST /api/v1/auth/device/register returns HTTP 200');
    const body = await res.json() as any;
    assert(body.success === true, 'Device registered successfully with status: true');
    assert(typeof body.token === 'string' && body.token.length > 30, 'Issued 30-day session token (JWT)');
    assert(body.device_id === testDeviceId, 'Registration echoes device_id');
    assert(body.security_level === 'STRONGBOX', 'Identified STRONGBOX hardware security level');
    sessionToken = body.token;
  }

  // --- Test Suite 4: Tamper Resistance (Forged Signature Rejection) ---
  console.log('\n[Suite 4: Cryptographic Tamper Resistance]');
  {
    // Request a fresh challenge
    const cRes = await request('/api/v1/auth/device/challenge', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ device_id: 'tampered-device-007' })
    }, env);
    const cBody = await cRes.json() as any;

    // Sign different/tampered data
    const fakeKey = crypto.generateKeyPairSync('ec', { namedCurve: 'prime256v1' });
    const fakeSigner = crypto.createSign('SHA256');
    fakeSigner.update('tampered_nonce_not_issued');
    const badSignature = fakeSigner.sign(fakeKey.privateKey).toString('base64');

    const res = await request('/api/v1/auth/device/register', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        device_id: 'tampered-device-007',
        public_key: publicKeyBase64,
        challenge_id: cBody.challenge_id,
        challenge: cBody.challenge,
        signature: badSignature
      })
    }, env);

    assert(res.status === 401, 'Tampered signature rejected with HTTP 401 Unauthorized');
  }

  // --- Test Suite 5: Replay Attack Resistance ---
  console.log('\n[Suite 5: Replay Attack Prevention (Single-Use Nonce)]');
  {
    // Replay the consumed challenge from Suite 3
    const res = await request('/api/v1/auth/device/register', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        device_id: testDeviceId,
        public_key: publicKeyBase64,
        challenge_id: issuedChallengeId,
        challenge: issuedChallengeHex,
        signature: signatureBase64
      })
    }, env);

    assert(res.status === 401, 'Replayed challenge rejected with HTTP 401 (single-use enforced)');
  }

  // --- Test Suite 6: Token Verification ---
  console.log('\n[Suite 6: Bearer Token & Device Verification]');
  {
    const res = await request('/api/v1/auth/verify', {
      method: 'POST',
      headers: {
        'Authorization': `Bearer ${sessionToken}`,
        'X-Device-Id': testDeviceId
      }
    }, env);

    assert(res.status === 200, 'POST /api/v1/auth/verify returns HTTP 200 for valid session');
    const body = await res.json() as any;
    assert(body.valid === true, 'Token verified as valid: true');
    assert(body.role === 'device', 'Token verified with role: device');

    const resInvalid = await request('/api/v1/auth/verify', {
      method: 'POST',
      headers: { 'Authorization': 'Bearer invalid.bogus.jwt' }
    }, env);
    assert(resInvalid.status === 401, 'Invalid Bearer token rejected with HTTP 401');
  }

  // --- Test Suite 7: Playback Synchronization (Watch Progress) ---
  console.log('\n[Suite 7: Multi-Device Playback Synchronization]');
  {
    const progressData = {
      media_id: 'tt1375666',
      media_type: 'movie',
      position_seconds: 4820.5,
      duration_seconds: 8880.0,
      completed: false
    };

    const postRes = await request('/api/v1/sync/progress', {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        'Authorization': `Bearer ${sessionToken}`
      },
      body: JSON.stringify(progressData)
    }, env);

    assert(postRes.status === 200, 'POST /api/v1/sync/progress returns HTTP 200');
    const postBody = await postRes.json() as any;
    assert(postBody.success === true, 'Progress sync reports success: true');
    assert(postBody.position_seconds === 4820.5, 'Playback position recorded accurately');

    const getRes = await request('/api/v1/sync/progress?media_id=tt1375666', {
      method: 'GET',
      headers: {
        'Authorization': `Bearer ${sessionToken}`
      }
    }, env);

    assert(getRes.status === 200, 'GET /api/v1/sync/progress returns HTTP 200');
    const getBody = await getRes.json() as any;
    assert(getBody.media_id === 'tt1375666', 'Synced progress echoes correct media_id');
    assert(getBody.position_seconds === 4820.5, 'Fetched position matches stored position');
  }

  // --- Test Suite 8: Dynamic Policy Check & Kill Switch ---
  console.log('\n[Suite 8: Dynamic App Policy & Kill Switch]');
  {
    const policyRes = await request('/api/v1/policy', {
      method: 'GET',
      headers: { 'X-Device-Id': testDeviceId }
    }, env);

    assert(policyRes.status === 200, 'GET /api/v1/policy returns HTTP 200');
    const policy = await policyRes.json() as any;
    assert(policy.min_version === '1.0.0', 'Policy reports minimum app version');
    assert(policy.kill_switch === false, 'Policy confirms kill_switch is false');
    assert(policy.status === 'active', 'Device status confirmed active');
  }

  // --- Test Suite 9: Stremio Catalog and Metadata ---
  console.log('\n[Suite 9: Stremio Catalog & Meta Fallback]');
  {
    const metaRes = await request('/stremio/meta/movie/tt1375666.json', { method: 'GET' }, env);
    assert(metaRes.status === 200, 'GET /stremio/meta/movie/tt1375666.json returns HTTP 200');
    const metaBody = await metaRes.json() as any;
    assert(metaBody.meta && metaBody.meta.id === 'tt1375666', 'Metadata returned for IMDb tt1375666');
  }

  console.log('\n================================================================');
  console.log(` RESULTS: ${passed} PASSED | ${failed} FAILED `);
  console.log('================================================================\n');

  if (failed > 0) {
    process.exit(1);
  }
}

runTests().catch(err => {
  console.error('Fatal test error:', err);
  process.exit(1);
});
