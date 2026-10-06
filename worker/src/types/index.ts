/**
 * Strong Type Definitions for HPrime / CNCVerse Edge Worker
 */

export interface Bindings {
  DB: D1Database;
  CACHE?: KVNamespace;
  ENVIRONMENT?: string;
  API_VERSION?: string;
  RENDER_BACKEND_URL: string;
  CF_ORIGIN_SECRET?: string;
  JWT_SECRET?: string;
  DEVICE_REGISTRATION_POLICY?: string;
}

// ============================================================================
// Stremio Addon Protocol v1 / v3 Types
// ============================================================================

export interface StremioManifest {
  id: string;
  version: string;
  name: string;
  description: string;
  resources: ('catalog' | 'meta' | 'stream' | 'subtitles')[];
  types: ('movie' | 'series' | 'anime' | 'other')[];
  catalogs: StremioCatalogDefinition[];
  idPrefixes?: string[];
  background?: string;
  logo?: string;
  contactEmail?: string;
  behaviorHints?: {
    adult?: boolean;
    p2p?: boolean;
    configurable?: boolean;
  };
}

export interface StremioCatalogDefinition {
  type: string;
  id: string;
  name: string;
  extraSupported?: string[];
  genres?: string[];
  extra?: Array<{
    name: string;
    isRequired?: boolean;
    options?: string[];
  }>;
}

export interface StremioMeta {
  id: string;
  type: string;
  name: string;
  poster?: string;
  posterShape?: 'poster' | 'landscape' | 'square';
  banner?: string;
  background?: string;
  logo?: string;
  description?: string;
  releaseInfo?: string;
  year?: string | number;
  imdbRating?: string | number;
  genres?: string[];
  cast?: string[];
  director?: string[];
  runtime?: string;
  trailers?: Array<{ source: string; type: string }>;
}

export interface StremioStream {
  name?: string;
  title: string;
  url?: string;
  sourceName?: string;
  group?: string;
  ytId?: string;
  infoHash?: string;
  fileIdx?: number;
  behaviorHints?: {
    notWebReady?: boolean;
    bingeGroup?: string;
    group?: string;
    audioUrl?: string;
    proxyHeaders?: {
      request?: Record<string, string>;
      response?: Record<string, string>;
    };
  };
  subtitles?: Array<{
    id: string;
    lang: string;
    url: string;
  }>;
}

export interface StremioStreamsResponse {
  streams: StremioStream[];
}

export interface StremioCatalogResponse {
  metas: StremioMeta[];
}

export interface StremioMetaResponse {
  meta: StremioMeta;
}

// ============================================================================
// Hardware Attestation & Auth Types
// ============================================================================

export interface DeviceMetadata {
  brand?: string;
  model?: string;
  os_version?: string | number;
  app_version?: string;
  build_id?: string;
}

export interface DeviceChallengeRequest {
  device_id?: string;
}

export interface DeviceChallengeResponse {
  success: boolean;
  challenge_id: string;
  challenge: string;
  expires_at: number;
}

export interface DeviceRegistrationRequest {
  device_id: string;
  public_key: string; // Base64 SPKI DER or raw 65-byte EC point
  challenge_id?: string;
  challenge: string;
  signature: string; // Base64 DER or IEEE P1363 signature over challenge
  device_metadata?: DeviceMetadata;
}

export interface DeviceRegistrationResponse {
  success: boolean;
  device_id: string;
  token?: string;
  expires_in?: number;
  status: string;
  security_level: string;
  message?: string;
}

export interface DeviceSessionTokenPayload {
  sub: string;
  sid: string;
  dev: string;
  role: 'device' | 'user' | 'admin';
  exp: number;
  iat: number;
}

// ============================================================================
// Sync & Watch Progress Types
// ============================================================================

export interface WatchProgressPayload {
  media_id: string;
  media_type: 'movie' | 'series';
  season?: number;
  episode?: number;
  position_seconds: number;
  duration_seconds: number;
  completed?: boolean;
}

export interface WatchProgressResponse {
  success: boolean;
  media_id?: string;
  position_seconds?: number;
  duration_seconds?: number;
  completed?: boolean;
  updated_at?: number;
}
