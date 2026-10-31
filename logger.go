package main

import (
	"net/http"
	"strings"

	"github.com/rs/zerolog/log"
)

func printLog(r *http.Request) {
	var headers []string
	for k, v := range r.Header {
		if k == "Authorization" {
			continue
		}
		headers = append(headers, k+": "+strings.Join(v, ", "))
	}
	log.Info().
		Str("host", r.Host).
		Str("method", r.Method).
		Str("url", r.URL.RequestURI()).
		Str("ip", parseIP(r)).
		Str("remote_addr", r.RemoteAddr).
		Str("agent", r.UserAgent()).
		Strs("headers", headers).
		Msg("request")
}

func parseIP(r *http.Request) string {
	if ip := r.Header.Get("Cf-Connecting-Ip"); ip != "" {
		return ip
	}
	return r.Header.Get("X-Forwarded-For")
}
