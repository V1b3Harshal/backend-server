import { StremioStream } from '../types';

const MX_USER_AGENT = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
const CLOUDFRONT_HLS_REGEX = /https:\/\/d3sgzbosmwirao\.cloudfront\.net\/[^\s"'\\]+h264_high\.m3u8/;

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
        },
      });
      if (resp.ok) {
        const html = await resp.text();
        const match = html.match(CLOUDFRONT_HLS_REGEX);
        if (match && match[0]) {
          let docTitle = '';
          const titleMatch = html.match(/"name":\[\{"@language":"[^"]*","@value":"([^"]+)"\}\]/);
          if (titleMatch && titleMatch[1]) {
            docTitle = titleMatch[1];
          }
          return { url: match[0], title: docTitle };
        }
      }
    } catch {
      // continue
    }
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
                    headers: { 'User-Agent': MX_USER_AGENT, 'Referer': 'https://www.mxplayer.in/' },
                  });
                  if (spResp.ok) {
                    const spHtml = await spResp.text();
                    const spMatch = spHtml.match(CLOUDFRONT_HLS_REGEX);
                    if (spMatch && spMatch[0]) {
                      streamUrl = spMatch[0];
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

  // Build Stremio streams for High (1080p), Main (720p), Base (480p)
  const highUrl = streamUrl;
  const mainUrl = streamUrl.replace('h264_high.m3u8', 'h264_main.m3u8');
  const baseUrl = streamUrl.replace('h264_high.m3u8', 'h264_base.m3u8');

  const displayTitle = resolvedTitle || 'MXPlayer';

  return [
    {
      name: 'HPrime [MXPlayer] • 1080p',
      title: `⚡ HPrime [MXPlayer] • 1080p\n${displayTitle} • Full HD • Direct CDN`,
      url: highUrl,
      sourceName: 'MXPlayer CDN',
      behaviorHints: {
        notWebReady: false,
        proxyHeaders: {
          request: {
            'User-Agent': MX_USER_AGENT,
            'Referer': 'https://www.mxplayer.in/',
          },
        },
      },
    },
    {
      name: 'HPrime [MXPlayer] • 720p',
      title: `⚡ HPrime [MXPlayer] • 720p\n${displayTitle} • HD • Fast CDN`,
      url: mainUrl,
      sourceName: 'MXPlayer CDN',
      behaviorHints: {
        notWebReady: false,
        proxyHeaders: {
          request: {
            'User-Agent': MX_USER_AGENT,
            'Referer': 'https://www.mxplayer.in/',
          },
        },
      },
    },
    {
      name: 'HPrime [MXPlayer] • 480p',
      title: `⚡ HPrime [MXPlayer] • 480p\n${displayTitle} • SD • Mobile Saver`,
      url: baseUrl,
      sourceName: 'MXPlayer CDN',
      behaviorHints: {
        notWebReady: false,
        proxyHeaders: {
          request: {
            'User-Agent': MX_USER_AGENT,
            'Referer': 'https://www.mxplayer.in/',
          },
        },
      },
    },
  ];
}
