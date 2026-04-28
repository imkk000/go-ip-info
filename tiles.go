package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"golang.org/x/net/proxy"
)

const osmTileURL = "https://tile.openstreetmap.org/%s/%s/%s.png"

var tileClient = buildTileClient()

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
		if _, err := strconv.Atoi(v); err != nil {
			http.Error(w, "invalid tile coordinates", http.StatusBadRequest)
			return
		}
	}

	upstream := fmt.Sprintf(osmTileURL, z, x, y)

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, upstream, nil)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", "go-ip-info/1.0")

	resp, err := tileClient.Do(req)
	if err != nil {
		http.Error(w, "tile fetch failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, resp.Body)
}
