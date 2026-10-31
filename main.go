package main

import (
	"context"
	"embed"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/rs/zerolog/log"
)

//go:embed public/netinfo.html
var netInfoHTMLTemplate string

//go:embed public/vendor
var vendorFS embed.FS

var addr = "127.0.0.1:9001"

const (
	ipLocationURL     = "https://ipapi.co/%s/json/"
	readHeaderTimeout = 30 * time.Second
)

func main() {
	if apiTokenHash == nil {
		log.Warn().Msg("API_TOKEN not set; ?ip= lookups are disabled")
	}

	mux := http.NewServeMux()
	handler := newNetInfo()

	vendorSub, _ := fs.Sub(vendorFS, "public/vendor")
	mux.Handle("/vendor/", http.StripPrefix("/vendor/", http.FileServer(http.FS(vendorSub))))
	mux.HandleFunc("/tiles/{z}/{x}/{y}", tileProxy)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		defer printLog(r)
		handler(w, r)
	})

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: readHeaderTimeout,
	}

	go func() {
		log.Info().Msgf("starting ip service on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal().Msgf("listen: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Fatal().Msgf("shutdown: %v", err)
	}
}
