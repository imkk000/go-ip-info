# go-ip-info — Claude Notes

## Build & Run

```sh
go build ./...
go run .                        # listens on 127.0.0.1:9001
GEOIP_DB=/path/to/city.mmdb go run .
```

Docker build uses `-X main.addr=:9000` to override the listen address to `:9000`.

## Project Layout

| File                  | Purpose                                                                                                       |
| --------------------- | ------------------------------------------------------------------------------------------------------------- |
| `main.go`             | Server setup, addr var, embed of HTML template and vendor assets                                              |
| `handler.go`          | HTTP logic, struct definitions, ipapi.co + whois helpers                                                      |
| `geoip.go`            | GeoIP logic: auto-download DB-IP, mmdb lookup via maxminddb                                                   |
| `logger.go`           | Request logging via zerolog; `parseIP` (reads Cloudflare headers)                                             |
| `tiles.go`            | Tile proxy (`/tiles/{z}/{x}/{y}`); configurable upstream via `TILE_URL`, optional SOCKS5, optional disk cache |
| `public/netinfo.html` | Go `html/template` rendered for browser requests                                                              |
| `public/vendor/`      | Embedded static assets: Leaflet JS, CSS, and marker images                                                    |
| `Dockerfile`          | Multi-stage build; final image is `alpine`, runs as `nobody`                                                  |

## Key Design Points

- IP is sourced from `Cf-Connecting-Ip`, falling back to `X-Forwarded-For` — service is designed to run behind Cloudflare.
- `?type=full` runs all three lookups concurrently (goroutines + buffered channels): ipapi.co (`location`), GeoIP mmdb (`geoip`), WHOIS (`whois`). All are best-effort; a failure omits that field without affecting the others.
- GeoIP DB: if `GEOIP_DB` is unset, `ensureDBIP()` in `geoip.go` auto-downloads DB-IP City Lite at startup, decompresses it, and caches to `$TMPDIR/dbip-city-lite-YYYY-MM.mmdb`. Download uses a 5-minute timeout and a 512 MB `io.LimitReader`. Uses `maxminddb-golang/v2` directly (not the geoip2 wrapper) so it works with any City-schema mmdb.
- `apiClient` in `handler.go` is built by `buildAPIClient()` at startup: routes through `SOCKS5_PROXY` if set, otherwise direct. Uses UUIDv7 as User-Agent per request (not browser headers). Timeout: 10s.
- `?ip=<ip>` (`auth.go` + `handler.go`) runs the full lookup for an arbitrary IP. Gated by `Authorization: Bearer <API_TOKEN>`, compared as SHA-256 digests with `subtle.ConstantTimeCompare`; disabled (401) when `API_TOKEN` is unset. IP is validated with `netip.ParseAddr` (zones rejected) before reaching ipapi.co/WHOIS. Response omits caller headers/UA/country. `Authorization` is never logged or echoed in `Headers`.
- Browser detection is a simple `Mozilla/5.0` substring check in User-Agent.
- `X-Forwarded-*` and `Cf-*` headers are stripped from the `Headers` map before rendering — they are used internally but not shown in the UI.
- Map tiles are proxied server-side at `/tiles/{z}/{x}/{y}` (`tiles.go`). Upstream URL is `TILE_URL` (defaults to OSM); uses `{z}/{x}/{y}` placeholders. `tileClient` is built at startup: if `SOCKS5_PROXY` is set it dials through it via `golang.org/x/net/proxy`. Outbound requests use randomised browser User-Agent + headers; `Referer` is never forwarded or set — no origin leaks to the tile server. If `TILE_CACHE_DIR` is set, tiles are cached at `{dir}/{z}/{x}/{y}.png` via atomic temp-file + rename; cache hits are served from disk without hitting upstream.
- Leaflet JS/CSS and marker images are embedded via `//go:embed public/vendor` in `main.go` and served at `/vendor/` using `fs.Sub` + `http.StripPrefix`.
- Map canvas uses `height: 60vh; min-height: 300px` — scales with viewport, floors at 300px on small screens.

## Adding a New Data Source for `?type=full`

1. Add a struct for the new data in `handler.go`.
2. Add a nullable pointer field to `NetInfo` with `json:",omitempty"`.
3. Write a lookup function and add a goroutine + buffered channel for it in the concurrent block inside `newNetInfo()`.
4. Add a `{{if .NewField}}` section to `public/netinfo.html` for browser display.

## Dependencies

| Module                                    | Use                                                          |
| ----------------------------------------- | ------------------------------------------------------------ |
| `github.com/rs/zerolog`                   | Structured JSON logging                                      |
| `github.com/google/uuid`                  | UUIDv7 for rotating User-Agent on outbound ipapi.co requests |
| `github.com/oschwald/maxminddb-golang/v2` | Low-level mmdb reads; works with DB-IP and MaxMind files     |
| `golang.org/x/net/proxy`                  | SOCKS5 dialer for tile and ipapi.co clients                  |
