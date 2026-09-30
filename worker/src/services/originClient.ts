import { Bindings, StremioStreamsResponse, StremioCatalogResponse } from '../types';

/**
 * Client for communicating with the Origin Go server (Railway / Render)
 * Protected with X-Origin-Secret header.
 */
export class OriginClient {
  private baseUrl: string;
  private originSecret?: string;

  constructor(env: Bindings) {
    this.baseUrl = (env.RENDER_BACKEND_URL || 'https://backend-server-b3uo.onrender.com').replace(/\/+$/, '');
    this.originSecret = env.CF_ORIGIN_SECRET;
  }

  /**
   * Dispatches a protected request to the origin Go service
   */
  async fetchOrigin(path: string, init: RequestInit = {}): Promise<Response> {
    const url = `${this.baseUrl}${path.startsWith('/') ? path : '/' + path}`;
    const headers = new Headers(init.headers || {});

    // Attach origin secret for upstream origin validation
    if (this.originSecret) {
      headers.set('X-Origin-Secret', this.originSecret);
    }
    headers.set('User-Agent', 'HPrime-Edge-Worker/1.0');

    return await fetch(url, {
      ...init,
      headers
    });
  }

  /**
   * Resolves media streams from the origin Go service
   */
  async getStreams(type: string, id: string): Promise<StremioStreamsResponse> {
    const path = `/stream/${type}/${id}.json`;
    const res = await this.fetchOrigin(path, { method: 'GET' });
    
    if (!res.ok) {
      console.warn(`Upstream stream resolution failed: ${res.status} ${res.statusText}`);
      return { streams: [] };
    }

    try {
      const data = await res.json() as StremioStreamsResponse;
      return data && Array.isArray(data.streams) ? data : { streams: [] };
    } catch (err) {
      console.error('Failed to parse upstream streams JSON:', err);
      return { streams: [] };
    }
  }

  /**
   * Fetches catalog metadata from origin Go service
   */
  async getCatalog(type: string, id: string, extra?: string): Promise<StremioCatalogResponse> {
    const path = extra ? `/catalog/${type}/${id}/${extra}.json` : `/catalog/${type}/${id}.json`;
    const res = await this.fetchOrigin(path, { method: 'GET' });

    if (!res.ok) {
      console.warn(`Upstream catalog fetch failed: ${res.status}`);
      return { metas: [] };
    }

    try {
      const data = await res.json() as StremioCatalogResponse;
      return data && Array.isArray(data.metas) ? data : { metas: [] };
    } catch (err) {
      console.error('Failed to parse upstream catalog JSON:', err);
      return { metas: [] };
    }
  }

  /**
   * Resolves subtitles from origin service
   */
  async getSubtitles(type: string, id: string): Promise<{ subtitles: Array<{ id: string; lang: string; url: string }> }> {
    const path = `/subtitles/${type}/${id}.json`;
    const res = await this.fetchOrigin(path, { method: 'GET' });

    if (!res.ok) {
      return { subtitles: [] };
    }

    try {
      const data = await res.json() as { subtitles: Array<{ id: string; lang: string; url: string }> };
      return data && Array.isArray(data.subtitles) ? data : { subtitles: [] };
    } catch {
      return { subtitles: [] };
    }
  }
}
