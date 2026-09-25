# CNC Verse CDN Resolution Service

High-efficiency, standalone streaming CDN resolver reverse-engineered from CNC Verse Mobile (`com.horis.cncverse`).

## Architecture & Deployment

- **Backend Microservice (Go)**: Runs on Render Free Tier (<20MB container footprint, <25MB RAM RSS).
- **Edge Gateway (Cloudflare Worker)**: Edge cache for search (30m) and resolved streaming URLs (2h).
- **Egress Proxying (Webshare API)**: Automatically syncs 30 residential/datacenter proxies across 3 verified Webshare accounts with dynamic 30-minute rotation.

### Verified Accounts & Tokens (from HRSL-Next):
- `clq112ubhda6pyk73zvbez2re0k7l10sv5jygkgn` (Account 1 - 10 proxies)
- `pafwr4muopu4i3uqm50hahag9vgyo01ok480b6ze` (Account 2 - 10 proxies)
- `zzgx11frw4x8qrbk0wjolzkk4knqni6x4o2fx53r` (Account 3 - 10 proxies)

## Local Execution

```bash
# Build
go build -o server cmd/server/main.go

# Run (fetches all 30 Webshare proxies automatically)
./server
```

## API Endpoints

- `GET /health`: Health and provider metrics.
- `GET /v1/search?q={title}&provider={all|nf|hs|pv|dp}`: Search catalog.
- `GET /v1/info?id={id}&provider={nf|hs|pv|dp}`: Title details and episode list.
- `GET /v1/resolve?id={id}&title={title}&provider={nf|hs|pv|dp}`: Resolved playable streaming CDN links (`.m3u8`) with required headers.
