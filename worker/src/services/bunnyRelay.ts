/**
 * Autonomous Bunny CDN Relay & Security Service
 * Handles signed token generation, IP/origin masking, and stream acceleration.
 */

import { StremioStream } from '../types';

export const BUNNY_ZONE_NAME = 'uncanny-stream';
export const BUNNY_HOSTNAME = 'uncanny-stream.b-cdn.net';
export const BUNNY_ZONE_ID = 6708574;
export const BUNNY_ZONE_SECURITY_KEY = '8dbd7be0-2406-4154-bb83-5329a20319e3';

/**
 * Generate SHA256 signature for Bunny CDN Token Authentication
 */
async function generateSha256Token(securityKey: string, path: string, expires: number): Promise<string> {
  const data = new TextEncoder().encode(`${securityKey}${path}${expires}`);
  const hashBuffer = await crypto.subtle.digest('SHA-256', data);
  const hashArray = Array.from(new Uint8Array(hashBuffer));
  const base64 = btoa(String.fromCharCode(...hashArray));
  return base64
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '');
}

/**
 * Signs a URL for delivery through uncanny-stream.b-cdn.net
 * @param path The URL path (e.g. /v1/hls/playlist.m3u8)
 * @param params Query parameters
 * @param ttlSeconds Token lifetime in seconds (default 4 hours = 14400s)
 */
export async function signBunnyStreamUrl(
  path: string,
  params: Record<string, string> = {},
  ttlSeconds: number = 14400
): Promise<string> {
  const normalizedPath = path.startsWith('/') ? path : `/${path}`;
  const expires = Math.floor(Date.now() / 1000) + ttlSeconds;
  const token = await generateSha256Token(BUNNY_ZONE_SECURITY_KEY, normalizedPath, expires);

  const urlParams = new URLSearchParams(params);
  urlParams.set('token', token);
  urlParams.set('expires', expires.toString());

  return `https://${BUNNY_HOSTNAME}${normalizedPath}?${urlParams.toString()}`;
}

/**
 * Transforms upstream streams to use the Bunny CDN relay with full masking & security tokens.
 */
export async function maskAndAccelerateStreams(
  streams: StremioStream[],
  ttlSeconds: number = 14400
): Promise<StremioStream[]> {
  if (!Array.isArray(streams) || streams.length === 0) {
    return [];
  }

  const securedStreams: StremioStream[] = [];

  for (const stream of streams) {
    if (!stream.url) {
      securedStreams.push(stream);
      continue;
    }

    try {
      const parsedUrl = new URL(stream.url);
      const pathname = parsedUrl.pathname;

      // Direct CDN sources (e.g. MXPlayer CloudFront) must NOT be rewritten through Edge Worker
      if (
        stream.sourceName === 'MXPlayer CDN' ||
        parsedUrl.hostname.includes('cloudfront.net') ||
        parsedUrl.hostname.includes('mxplayer.in')
      ) {
        securedStreams.push({
          ...stream,
          behaviorHints: {
            ...stream.behaviorHints,
            notWebReady: false
          }
        });
        continue;
      }

      // For HLS playlists (.m3u8), route via the Cloudflare Edge Worker gateway (backend.hprime.xyz).
      // The child playlist dynamically references MPEG-TS segments accelerated and cached by Bunny CDN.
      // Routing .m3u8 playlists through Bunny CDN causes static path cache collisions on variants.
      let targetUrl: string;
      if (pathname.endsWith('.m3u8') || pathname.includes('/v1/hls/')) {
        targetUrl = `https://backend.hprime.xyz${pathname}${parsedUrl.search}`;
      } else {
        const params: Record<string, string> = {};
        parsedUrl.searchParams.forEach((val, key) => {
          params[key] = val;
        });
        targetUrl = await signBunnyStreamUrl(pathname, params, ttlSeconds);
      }

      securedStreams.push({
        ...stream,
        name: stream.name ? stream.name.replace(/CNC\s*Verse/gi, '⚡ HPrime') : '⚡ HPrime Turbo',
        title: `${stream.title || ''}\n🛡️ Protected by Uncanny CDN Edge Relay`,
        url: targetUrl,
        behaviorHints: {
          ...stream.behaviorHints,
          notWebReady: false,
          proxyHeaders: {
            request: {
              'User-Agent': 'Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Mobile Safari/537.36',
              'X-Bunny-Relay': BUNNY_HOSTNAME,
              ...(stream.behaviorHints?.proxyHeaders?.request || {})
            }
          }
        }
      });
    } catch {
      // Fallback to original stream if URL parsing fails
      securedStreams.push(stream);
    }
  }

  return securedStreams;
}
