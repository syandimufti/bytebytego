// Package business holds the proximity-service domain: the Business entity, its
// storage repository, and the Service that orchestrates persistence and the
// spatial index behind CRUD and nearby search.
package business

import "bytebytego/internal/geo"

// Business is a place that can be found by proximity search.
type Business struct {
	ID       string
	Name     string
	Address  string
	City     string
	State    string
	Country  string
	Location geo.Point
}

// SearchResult pairs a business with its exact distance from the query center,
// in meters. Results are ordered nearest-first.
type SearchResult struct {
	Business       Business
	DistanceMeters float64
}
