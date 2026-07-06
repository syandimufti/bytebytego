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
	"os"
	"os/signal"
	"syscall"
	"time"

	"bytebytego/internal/business"
	"bytebytego/internal/geo"
	"bytebytego/internal/httpapi"
	"bytebytego/internal/spatial"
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

// seed loads a small cluster of San Francisco landmarks so the API returns data
// out of the box. Businesses are created in order, so they receive IDs "1".."N".
func seed(svc *business.Service) {
	sample := []business.Business{
		{Name: "Ferry Building", City: "San Francisco", Location: geo.Point{Lat: 37.7955, Lng: -122.3937}},
		{Name: "Union Square", City: "San Francisco", Location: geo.Point{Lat: 37.7880, Lng: -122.4075}},
		{Name: "Coit Tower", City: "San Francisco", Location: geo.Point{Lat: 37.8024, Lng: -122.4058}},
		{Name: "Ghirardelli Square", City: "San Francisco", Location: geo.Point{Lat: 37.8058, Lng: -122.4229}},
		{Name: "Painted Ladies", City: "San Francisco", Location: geo.Point{Lat: 37.7762, Lng: -122.4327}},
		{Name: "Golden Gate Park", City: "San Francisco", Location: geo.Point{Lat: 37.7694, Lng: -122.4862}},
		{Name: "Twin Peaks", City: "San Francisco", Location: geo.Point{Lat: 37.7544, Lng: -122.4477}},
		{Name: "Oracle Park", City: "San Francisco", Location: geo.Point{Lat: 37.7786, Lng: -122.3893}},
		{Name: "Palace of Fine Arts", City: "San Francisco", Location: geo.Point{Lat: 37.8029, Lng: -122.4485}},
		{Name: "Fisherman's Wharf", City: "San Francisco", Location: geo.Point{Lat: 37.8080, Lng: -122.4177}},
	}
	for _, b := range sample {
		if _, err := svc.Create(b); err != nil {
			log.Printf("proximity: seed %q failed: %v", b.Name, err)
		}
	}
	fmt.Fprintf(os.Stderr, "proximity: seeded %d businesses\n", len(sample))
}
