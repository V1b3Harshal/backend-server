import { StremioStream } from '../types';

const MX_USER_AGENT = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
function extractCloudFrontHls(html: string): string {
  const unescaped = html.replace(/\\\//g, '/');
  const match = unescaped.match(/https:\/\/d3sgzbosmwirao\.cloudfront\.net\/[^\s"']+\.m3u8/);
  if (match && match[0]) {
    let url = match[0];
    if (!url.endsWith('h264_high.m3u8')) {
      url = url.substring(0, url.lastIndexOf('/') + 1) + 'h264_high.m3u8';
    }
    return url;
  }
  return '';
}

async function fetchStreamFromDetailPage(id: string): Promise<{ url: string; title: string }> {
  const endpoints = [
    `https://www.mxplayer.in/detail/movie/${id}`,
    `https://www.mxplayer.in/detail/episode/${id}`,
    `https://www.mxplayer.in/detail/video/${id}`,
    `https://www.mxplayer.in/detail/show/${id}`,
  ];

  for (const ep of endpoints) {
    try {
      const resp = await fetch(ep, {
        headers: {
          'User-Agent': MX_USER_AGENT,
          'Accept': 'text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8',
          'Referer': 'https://www.mxplayer.in/',
          'X-Forwarded-For': '49.36.128.1',
          'X-Real-IP': '49.36.128.1',
          'CF-IPCountry': 'IN',
        },
      });
      if (resp.ok) {
        const html = await resp.text();
        const extracted = extractCloudFrontHls(html);
        if (extracted) {
          let docTitle = '';
          const titleMatch = html.match(/"name":\s*(\[\{"@language":"[^"]*","@value":"([^"]+)"\}\]|"([^"]+)")/);
          if (titleMatch) {
            docTitle = titleMatch[2] || titleMatch[3] || '';
          }
          return { url: extracted, title: docTitle };
        }
      }
    } catch {
      // continue
    }
  }

  // Fallback: If it's a 32-character hex ID, construct standard CloudFront HLS path directly
  if (/^[a-f0-9]{32}$/i.test(id)) {
    return {
      url: `https://d3sgzbosmwirao.cloudfront.net/video/${id}/4/hls/h264_high.m3u8`,
      title: '',
    };
  }

  return { url: '', title: '' };
}

export async function resolveMXEdgeStreams(type: string, id: string, title?: string): Promise<StremioStream[]> {
  const cleanId = id.replace(/^(cnc_|mx_)/, '');
  const isMXId = id.startsWith('cnc_') || id.startsWith('mx_') || /^[a-f0-9]{32}$/i.test(id);

  let streamUrl = '';
  let resolvedTitle = title || '';

  // 1. If it's an MX ID, try direct web detail scrape
  if (isMXId) {
    const detail = await fetchStreamFromDetailPage(cleanId);
    if (detail.url) {
      streamUrl = detail.url;
      if (detail.title) resolvedTitle = detail.title;
    }
  }

  // 2. If no stream yet and we have a title, search MXPlayer web API
  if (!streamUrl && resolvedTitle) {
    try {
      const searchResp = await fetch(`https://api.mxplayer.in/v1/web/search/resultv2?query=${encodeURIComponent(resolvedTitle)}`, {
        method: 'POST',
        headers: {
          'User-Agent': MX_USER_AGENT,
          'Content-Type': 'application/json',
          'Referer': 'https://www.mxplayer.in/',
          'Accept': 'application/json',
        },
        body: JSON.stringify({}),
      });

      if (searchResp.ok) {
        const data = await searchResp.json() as any;
        const sections = data?.sections || [];
        for (const sec of sections) {
          for (const item of (sec.items || [])) {
            const itemTitle = (item.title || '').trim().toLowerCase();
            const targetTitle = resolvedTitle.trim().toLowerCase();
            const isMatch = item.id === cleanId || itemTitle === targetTitle || itemTitle.includes(targetTitle) || targetTitle.includes(itemTitle);

            if (isMatch) {
              if (item.title) resolvedTitle = item.title;

              // A. Try direct detail page using item.id
              if (item.id) {
                const itemDetail = await fetchStreamFromDetailPage(item.id);
                if (itemDetail.url) {
                  streamUrl = itemDetail.url;
                  break;
                }
              }

              // B. Try item stream object or videoHash
              const hls = item.stream?.thirdParty?.hlsUrl || item.stream?.hls?.high || item.stream?.mxplay?.hls?.high;
              if (hls) {
                streamUrl = hls.startsWith('http') ? hls : `https://d3sgzbosmwirao.cloudfront.net/${hls.replace(/^\//, '')}`;
              } else if (item.videoHash) {
                streamUrl = `https://d3sgzbosmwirao.cloudfront.net/video/${item.videoHash}/4/hls/h264_high.m3u8`;
              } else if (item.shareUrl) {
                try {
                  const sharePageUrl = `https://www.mxplayer.in${item.shareUrl.startsWith('/') ? '' : '/'}${item.shareUrl}`;
                  const spResp = await fetch(sharePageUrl, {
                    headers: {
                      'User-Agent': MX_USER_AGENT,
                      'Accept': 'text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8',
                      'Referer': 'https://www.mxplayer.in/',
                      'X-Forwarded-For': '49.36.128.1',
                      'X-Real-IP': '49.36.128.1',
                      'CF-IPCountry': 'IN',
                    },
                  });
                  if (spResp.ok) {
                    const spHtml = await spResp.text();
                    const spUrl = extractCloudFrontHls(spHtml);
                    if (spUrl) {
                      streamUrl = spUrl;
                    }
                  }
                } catch {
                  // ignore
                }
              }

              if (streamUrl) break;
            }
          }
          if (streamUrl) break;
        }
      }
    } catch {
      // ignore
    }
  }

  if (!streamUrl) {
    return [];
  }

  // Build Stremio streams with synchronized audioUrl & subtitles
  // MXPlayer CDN separates audio into audio_128000_0_96.m3u8 and subtitles into subtitle_eng.m3u8
  const basePath = streamUrl.substring(0, streamUrl.lastIndexOf('/') + 1);
  const audioUrl = basePath ? `${basePath}audio_128000_0_96.m3u8` : undefined;
  const subtitleUrl = basePath ? `${basePath}subtitle_eng.m3u8` : undefined;

  const subtitles = subtitleUrl ? [
    {
      id: 'en',
      lang: 'English',
      url: subtitleUrl,
    }
  ] : undefined;

  const p1080Url = basePath ? `${basePath}h264_1080_high_5800k.m3u8` : streamUrl;
  const p720Url = basePath ? `${basePath}h264_720_high_3000k.m3u8` : streamUrl.replace('h264_high.m3u8', 'h264_main.m3u8');
  const p480Url = basePath ? `${basePath}h264_480_high_1750k.m3u8` : streamUrl.replace('h264_high.m3u8', 'h264_base.m3u8');
  const autoUrl = streamUrl; // Master multi-bitrate playlist

  const displayTitle = resolvedTitle || 'MXPlayer';
  const providerGroup = 'HPrime [MX Player]';
  const proxyHeaders = {
    request: {
      'User-Agent': MX_USER_AGENT,
      'Referer': 'https://www.mxplayer.in/',
    },
  };

  return [
    {
      name: 'HPrime [MX Player] • 1080p',
      title: `⚡ HPrime [MX Player] • 1080p\n${displayTitle} • Full HD • Direct CDN`,
      url: p1080Url,
      sourceName: 'MXPlayer CDN',
      group: providerGroup,
      behaviorHints: {
        notWebReady: false,
        group: providerGroup,
        audioUrl: audioUrl,
        proxyHeaders: proxyHeaders,
      },
      subtitles: subtitles,
    },
    {
      name: 'HPrime [MX Player] • 720p',
      title: `⚡ HPrime [MX Player] • 720p\n${displayTitle} • HD • Fast CDN`,
      url: p720Url,
      sourceName: 'MXPlayer CDN',
      group: providerGroup,
      behaviorHints: {
        notWebReady: false,
        group: providerGroup,
        audioUrl: audioUrl,
        proxyHeaders: proxyHeaders,
      },
      subtitles: subtitles,
    },
    {
      name: 'HPrime [MX Player] • 480p',
      title: `⚡ HPrime [MX Player] • 480p\n${displayTitle} • SD • Mobile Saver`,
      url: p480Url,
      sourceName: 'MXPlayer CDN',
      group: providerGroup,
      behaviorHints: {
        notWebReady: false,
        group: providerGroup,
        audioUrl: audioUrl,
        proxyHeaders: proxyHeaders,
      },
      subtitles: subtitles,
    },
    {
      name: 'HPrime [MX Player] • Auto (Adaptive)',
      title: `⚡ HPrime [MX Player] • Auto\n${displayTitle} • Multi-Bitrate Master HLS`,
      url: autoUrl,
      sourceName: 'MXPlayer CDN',
      group: providerGroup,
      behaviorHints: {
        notWebReady: false,
        group: providerGroup,
        proxyHeaders: proxyHeaders,
      },
      subtitles: subtitles,
    },
  ];
}
