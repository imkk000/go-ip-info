package main

import (
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/proxy"
)

var browserUserAgents = []string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36",
	"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/136.0.0.0 Safari/537.36",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:138.0) Gecko/20100101 Firefox/138.0",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.4 Safari/605.1.15",
}

func randomUserAgent() string {
	return browserUserAgents[rand.IntN(len(browserUserAgents))]
}

func setBrowserHeaders(req *http.Request) {
	req.Header.Set("User-Agent", randomUserAgent())
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/svg+xml,image/*;q=0.8,*/*;q=0.5")
	req.Header.Set("Accept-Language", "en-US,en;q=0.5")
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	req.Header.Set("DNT", "1")
	req.Header.Set("Connection", "keep-alive")
}

const osmTileURL = "https://tile.openstreetmap.org/{z}/{x}/{y}.png"

var (
	tileClient   = buildTileClient()
	tileCacheDir = os.Getenv("TILE_CACHE_DIR")
	tileURL      = func() string {
		if u := os.Getenv("TILE_URL"); u != "" {
			return u
		}
		return osmTileURL
	}()
)

func buildTileURL(z, x, y string) string {
	r := strings.NewReplacer("{z}", z, "{x}", x, "{y}", y)
	return r.Replace(tileURL)
}

func buildTileClient() *http.Client {
	transport := &http.Transport{}

	if socks5 := os.Getenv("SOCKS5_PROXY"); socks5 != "" {
		u, err := url.Parse(socks5)
		if err == nil {
			dialer, err := proxy.FromURL(u, proxy.Direct)
			if err == nil {
				if cd, ok := dialer.(proxy.ContextDialer); ok {
					transport.DialContext = cd.DialContext
				}
			}
		}
	}

	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: transport,
	}
}

func tileProxy(w http.ResponseWriter, r *http.Request) {
	z := r.PathValue("z")
	x := r.PathValue("x")
	y := r.PathValue("y")

	for _, v := range []string{z, x, y} {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			http.Error(w, "invalid tile coordinates", http.StatusBadRequest)
			return
		}
	}

	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=86400")

	if tileCacheDir != "" {
		cachePath := filepath.Join(tileCacheDir, z, x, y+".png")
		if !strings.HasPrefix(cachePath, filepath.Clean(tileCacheDir)+string(filepath.Separator)) {
			http.Error(w, "invalid tile coordinates", http.StatusBadRequest)
			return
		}
		if serveCached(w, cachePath) {
			return
		}
		data, err := fetchTile(r, z, x, y)
		if err != nil {
			http.Error(w, "tile fetch failed", http.StatusBadGateway)
			return
		}
		saveTile(cachePath, data)
		w.Write(data)
		return
	}

	// no cache — stream directly
	upstream := buildTileURL(z, x, y)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstream, nil)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	setBrowserHeaders(req)

	resp, err := tileClient.Do(req)
	if err != nil {
		http.Error(w, "tile fetch failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		w.Header().Del("Cache-Control")
		http.Error(w, "tile unavailable", resp.StatusCode)
		return
	}
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(http.StatusOK)
	io.Copy(w, resp.Body)
}

// serveCached writes the cached tile to w and returns true if the file exists.
func serveCached(w http.ResponseWriter, path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	io.Copy(w, f)
	return true
}

// fetchTile downloads a tile from OSM and returns the raw bytes.
func fetchTile(r *http.Request, z, x, y string) ([]byte, error) {
	upstream := buildTileURL(z, x, y)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstream, nil)
	if err != nil {
		return nil, err
	}
	setBrowserHeaders(req)

	resp, err := tileClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("upstream status %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 512<<10)) // 512 KB max per tile
}

// saveTile atomically writes data to path, creating parent dirs as needed.
func saveTile(path string, data []byte) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "tile-*.tmp")
	if err != nil {
		return
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return
	}
	tmp.Close()
	os.Rename(tmpName, path) //nolint:errcheck
}
