// Command addon runs the Muzo Data addon for BitChord as a long-lived HTTP
// server (VPS, Docker, Render, Fly.io...).
//
//	PORT=8787 go run ./cmd/addon
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/myself-tsuki/bitchord-addon/internal/addon"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8787"
	}

	// Docker HEALTHCHECK on distroless (no shell, no curl): `addon -healthcheck`.
	if len(os.Args) > 1 && os.Args[1] == "-healthcheck" {
		c := &http.Client{Timeout: 3 * time.Second}
		res, err := c.Get("http://127.0.0.1:" + port + "/health")
		if err != nil || res.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		os.Exit(0)
	}

	s := addon.New()
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           recoverer(s),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		// Never log request URLs: they contain the listener's API key.
		ErrorLog: log.New(os.Stderr, "http: ", 0),
	}

	go func() {
		log.Printf("Muzo Data BitChord addon %s listening on :%s", addon.Version, port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	// Exit cleanly on `docker stop`, systemd restarts or Ctrl+C.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	<-ctx.Done()

	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	s.Wait()
	log.Print("stopped")
}

// recoverer turns a panic into a 500 without logging the (secret) URL.
func recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Print("request failed: internal error")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(`{"error":"Internal error"}`))
			}
		}()
		next.ServeHTTP(w, r)
	})
}
