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
	mux := http.NewServeMux()
	handler := newNetInfo()

	vendorSub, _ := fs.Sub(vendorFS, "public/vendor")
	mux.Handle("/vendor/", http.StripPrefix("/vendor/", http.FileServer(http.FS(vendorSub))))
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
		if err := server.ListenAndServe(); err != nil {
			log.Fatal().Msgf("listen: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	<-sig

	if err := server.Shutdown(context.Background()); err != nil {
		log.Fatal().Msgf("shutdown: %v", err)
	}
}
