// Command proximity runs the Proximity Service: an in-memory HTTP/JSON API for
// finding nearby businesses. It wires an in-memory repository and a pluggable
// spatial index (selected with -index), seeds sample data, and serves requests.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"bytebytego/internal/proximity/business"
	"bytebytego/internal/proximity/httpapi"
	"bytebytego/internal/proximity/spatial"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	indexName := flag.String("index", "geohash", "spatial index: geohash | quadtree")
	flag.Parse()

	index, err := newIndex(*indexName)
	if err != nil {
		log.Fatalf("proximity: %v", err)
	}

	svc := business.NewService(business.NewMemRepository(), index)
	seed(svc)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.NewServer(svc),
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Shut down cleanly on Ctrl-C / SIGTERM.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("proximity: listening on %s (index=%s)", *addr, *indexName)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("proximity: server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("proximity: shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("proximity: graceful shutdown failed: %v", err)
	}
}

// newIndex builds the spatial index named by the -index flag.
func newIndex(name string) (spatial.Index, error) {
	switch name {
	case "geohash":
		return spatial.NewGeohashIndex(), nil
	case "quadtree":
		return spatial.NewQuadtreeIndex(), nil
	default:
		return nil, fmt.Errorf("unknown index %q (want: geohash or quadtree)", name)
	}
}
