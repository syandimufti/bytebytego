// Package friends holds the nearby-friends domain: users, the friendship
// graph, and the Service that fans location updates out to friends (pub/sub)
// and answers nearby-friend snapshots (presence + exact distance).
package friends

import (
	"time"

	"bytebytego/internal/geo"
)

// User is a member of the friendship graph.
type User struct {
	ID   string
	Name string
}

// LocationUpdate is published to each friend's topic when a user reports a
// location; it is what the SSE stream carries.
type LocationUpdate struct {
	UserID   string
	Name     string
	Location geo.Point
	At       time.Time
}

// NearbyFriend is one row of the snapshot: an online friend within radius.
type NearbyFriend struct {
	User           User
	Location       geo.Point
	DistanceMeters float64
	UpdatedAt      time.Time
}

// Roster pairs a user with their friend IDs, for listing.
type Roster struct {
	User      User
	FriendIDs []string
}
