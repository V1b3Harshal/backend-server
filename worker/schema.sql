-- ============================================================================
-- HPrime / CNCVerse Edge Database Schema (Cloudflare D1 SQLite)
-- Production Clean Schema for Hardware Attestation, Stremio Streams & Sync
-- ============================================================================

-- Devices Table: Hardware-attested Android devices
CREATE TABLE IF NOT EXISTS devices (
  device_id TEXT PRIMARY KEY,
  public_key TEXT NOT NULL,
  key_algorithm TEXT NOT NULL DEFAULT 'ECDSA-P256',
  key_security_level TEXT DEFAULT 'SOFTWARE',
  attestation_status TEXT DEFAULT 'verified',
  app_version TEXT,
  created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
  last_seen_at DATETIME DEFAULT CURRENT_TIMESTAMP,
  revoked_at DATETIME
);

-- Device Challenges: Cryptographic nonces for hardware proof-of-possession
CREATE TABLE IF NOT EXISTS device_challenges (
  challenge_id TEXT PRIMARY KEY,
  challenge TEXT NOT NULL UNIQUE,
  device_id TEXT,
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);

-- Device Sessions: Active authenticated device sessions
CREATE TABLE IF NOT EXISTS device_sessions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id TEXT NOT NULL,
  email TEXT,
  device_id TEXT NOT NULL,
  device_meta TEXT,
  session_token_hash TEXT NOT NULL UNIQUE,
  status TEXT DEFAULT 'active',
  created_at INTEGER NOT NULL,
  last_active INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);

-- Blacklisted Devices: Administrative device ban list
CREATE TABLE IF NOT EXISTS blacklisted_devices (
  device_id TEXT PRIMARY KEY,
  reason TEXT,
  blacklisted_at DATETIME DEFAULT CURRENT_TIMESTAMP,
  blacklisted_by TEXT
);

-- Watch Progress: Multi-device synchronized playback state
CREATE TABLE IF NOT EXISTS watch_progress (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id TEXT NOT NULL,
  media_id TEXT NOT NULL,
  media_type TEXT NOT NULL DEFAULT 'movie',
  season INTEGER,
  episode INTEGER,
  position_seconds REAL NOT NULL DEFAULT 0,
  duration_seconds REAL NOT NULL DEFAULT 0,
  completed BOOLEAN DEFAULT 0,
  updated_at INTEGER NOT NULL,
  UNIQUE(user_id, media_id, season, episode)
);

-- Bookmarks: Saved watchlist items
CREATE TABLE IF NOT EXISTS bookmarks (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id TEXT NOT NULL,
  media_id TEXT NOT NULL,
  media_type TEXT NOT NULL DEFAULT 'movie',
  title TEXT NOT NULL,
  poster TEXT,
  created_at INTEGER NOT NULL,
  UNIQUE(user_id, media_id)
);

-- Stream Cache: Persistent cache for resolved streams
CREATE TABLE IF NOT EXISTS stream_cache (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  cache_key TEXT NOT NULL UNIQUE,
  media_id TEXT NOT NULL,
  season INTEGER,
  episode INTEGER,
  streams_json TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL
);

-- App Policy: Dynamic version enforcement, kill switches, feature flags
CREATE TABLE IF NOT EXISTS app_policy (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL,
  description TEXT,
  updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- App Metrics: Anonymized crash/latency/error reports
CREATE TABLE IF NOT EXISTS app_metrics (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  device_id TEXT,
  event_type TEXT NOT NULL,
  event_data TEXT,
  created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

-- Indexes for high-throughput queries
CREATE INDEX IF NOT EXISTS idx_devices_last_seen ON devices(last_seen_at);
CREATE INDEX IF NOT EXISTS idx_sessions_token_hash ON device_sessions(session_token_hash);
CREATE INDEX IF NOT EXISTS idx_sessions_device ON device_sessions(device_id);
CREATE INDEX IF NOT EXISTS idx_challenges_expires ON device_challenges(expires_at);
CREATE INDEX IF NOT EXISTS idx_watch_progress_user ON watch_progress(user_id);
CREATE INDEX IF NOT EXISTS idx_stream_cache_key ON stream_cache(cache_key);
CREATE INDEX IF NOT EXISTS idx_stream_cache_expires ON stream_cache(expires_at);

-- Default system policies
INSERT OR IGNORE INTO app_policy (key, value, description)
VALUES 
  ('min_app_version', '1.0.0', 'Minimum supported mobile app version'),
  ('latest_app_version', '1.1.0', 'Latest available mobile app version'),
  ('kill_switch', 'false', 'Global kill switch for client access'),
  ('registration_mode', 'open', 'Device registration mode: open or strict');
