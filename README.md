# go-ip-info

A lightweight HTTP service that returns network and geolocation information about the requesting client. Ported from an internal gateway.

## Endpoints

| Path              | Description                                                                                  |
| ----------------- | -------------------------------------------------------------------------------------------- |
| `GET /`           | Basic info: IP, country (from Cloudflare header), user-agent, all request headers            |
| `GET /?type=full` | Full info: adds ipapi.co location, DB-IP GeoIP location (auto-downloaded), and WHOIS lookup  |
| `GET /?ip=<ip>`   | Full lookup for an arbitrary IPv4/IPv6 address. Requires `Authorization: Bearer <API_TOKEN>` |

`?ip=` responses contain only `ip`, `location`, `geoip`, and `whois` (no caller headers). Missing or wrong token returns `401`; a malformed IP returns `400`. If `API_TOKEN` is unset, `?ip=` is disabled and always returns `401`.

```sh
curl -H "Authorization: Bearer $API_TOKEN" "http://127.0.0.1:9001/?ip=1.1.1.1"
```

Generate a token with `openssl rand -hex 32`.

Browser requests (`User-Agent` contains `Mozilla/5.0`) receive an HTML page with a Leaflet map. All other clients receive JSON.

Map tiles are proxied server-side at `/tiles/{z}/{x}/{y}` — the browser never contacts the tile server directly and no `Referer` header is forwarded upstream. Leaflet JS/CSS assets and marker images are embedded in the binary and served from `/vendor/`. The upstream tile server is configurable via `TILE_URL`; if `SOCKS5_PROXY` is set, tile fetches are routed through it. Tiles can be cached on disk with `TILE_CACHE_DIR`.

## Running

### Docker

```sh
docker build -t go-ip-info .
docker run -p 9000:9000 go-ip-info
```

The service listens on port **9000** inside the container (set via build ldflags).

### Local

```sh
go run .
```

Listens on `127.0.0.1:9001` by default.

## GeoIP

On startup, the service automatically downloads the [DB-IP City Lite](https://db-ip.com/db/lite/city) database (free, no registration) and caches it in the system temp directory. The file is ~40 MB compressed. The cached copy is keyed by month, so it re-downloads automatically on the first startup of a new month.

To use a custom `.mmdb` file (MaxMind GeoLite2/GeoIP2 or any City-schema mmdb) instead:

```sh
docker run -p 9000:9000 \
  -v /path/to/GeoLite2-City.mmdb:/data/city.mmdb \
  -e GEOIP_DB=/data/city.mmdb \
  go-ip-info
```

## Environment Variables

| Variable         | Default                                                | Description                                                                         |
| ---------------- | ------------------------------------------------------ | ----------------------------------------------------------------------------------- |
| `API_TOKEN`      | _(disabled)_                                           | Static bearer token required for `?ip=` lookups                                     |
| `GEOIP_DB`       | _(auto-download DB-IP City Lite)_                      | Path to a custom `.mmdb` City database; skips auto-download                         |
| `SOCKS5_PROXY`   | _(direct)_                                             | SOCKS5 proxy for all outbound fetches (tiles + ipapi.co), e.g. `socks5://host:1080` |
| `TILE_CACHE_DIR` | _(disabled)_                                           | Directory to cache tile images on disk; layout is `{z}/{x}/{y}.png`                 |
| `TILE_URL`       | OSM (`https://tile.openstreetmap.org/{z}/{x}/{y}.png`) | Upstream tile server template; use `{z}`, `{x}`, `{y}` placeholders                 |

## Response Fields (`?type=full`)

```json
{
  "country": "US",
  "ip": "1.2.3.4",
  "userAgent": "...",
  "headers": { ... },
  "location": { ... },
  "geoip": {
    "city": "Mountain View",
    "region": "California",
    "country": "United States",
    "country_code": "US",
    "continent": "NA",
    "latitude": 37.386,
    "longitude": -122.0838
  },
  "whois": "..."
}
```
