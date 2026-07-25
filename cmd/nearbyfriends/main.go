// Command nearbyfriends runs the Nearby Friends service: an in-memory
// HTTP/JSON API where users report their location and receive friends'
// locations live over SSE. It wires the friendship repository, TTL presence
// cache, and pub/sub hub together, seeds sample users, and serves requests.
package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"bytebytego/internal/nearbyfriends/friends"
	"bytebytego/internal/nearbyfriends/httpapi"
	"bytebytego/internal/nearbyfriends/presence"
	"bytebytego/internal/nearbyfriends/pubsub"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	ttl := flag.Duration("ttl", 10*time.Minute, "presence TTL: a user is offline this long after their last report")
	radius := flag.Float64("radius", 8000, "default nearby radius in meters when ?radius= is omitted")
	flag.Parse()

	if *ttl <= 0 {
		log.Fatalf("nearbyfriends: -ttl must be positive, got %s", *ttl)
	}
	if *radius <= 0 {
		log.Fatalf("nearbyfriends: -radius must be positive, got %v", *radius)
	}

	repo := friends.NewMemRepository()
	cache := presence.NewCache(*ttl)
	hub := pubsub.NewHub[friends.LocationUpdate]()
	svc := friends.NewService(repo, cache, hub)
	seed(repo, svc)

	// Shut down cleanly on Ctrl-C / SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.NewServer(svc, *radius),
		ReadHeaderTimeout: 5 * time.Second,
		// Request contexts derive from BaseContext, so canceling the signal
		// context ends every live SSE loop and lets Shutdown finish promptly.
		// Do not add WriteTimeout: it would kill long-lived streams.
		BaseContext: func(net.Listener) context.Context { return ctx },
	}

	go func() {
		log.Printf("nearbyfriends: listening on %s (ttl=%s, default radius=%.0fm)", *addr, *ttl, *radius)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("nearbyfriends: server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("nearbyfriends: shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("nearbyfriends: graceful shutdown failed: %v", err)
	}
}
