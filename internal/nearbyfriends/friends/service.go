package friends

import (
	"errors"
	"sort"
	"time"

	"bytebytego/internal/geo"
	"bytebytego/internal/nearbyfriends/presence"
	"bytebytego/internal/nearbyfriends/pubsub"
)

// ErrInvalidLocation is returned when a reported location is out of range.
var ErrInvalidLocation = errors.New("invalid location")

// ErrInvalidRadius is returned for a non-positive search radius.
var ErrInvalidRadius = errors.New("invalid radius")

// Service is the write path (UpdateLocation: presence write + fanout-on-write
// publish to every friend's topic) and the read paths (NearbyFriends snapshot,
// Subscribe for the live stream, Location for self-presence).
type Service struct {
	repo     Repository
	presence *presence.Cache
	hub      *pubsub.Hub[LocationUpdate]
	now      func() time.Time // injectable clock for tests
}

// NewService wires the friendship graph, presence cache, and pub/sub hub.
func NewService(repo Repository, cache *presence.Cache, hub *pubsub.Hub[LocationUpdate]) *Service {
	return &Service{repo: repo, presence: cache, hub: hub, now: time.Now}
}

// UpdateLocation records the user's current location and publishes it to the
// topic of each of their friends (topic = friend's user ID). This is
// fanout-on-write: the cost of a report is one publish per friend, and a
// reader only ever watches their own topic. Publishing never blocks; the
// publisher does not know or care who is listening.
func (s *Service) UpdateLocation(userID string, p geo.Point) error {
	if !p.Valid() {
		return ErrInvalidLocation
	}
	u, err := s.repo.Get(userID)
	if err != nil {
		return err
	}
	friendIDs, err := s.repo.Friends(userID)
	if err != nil {
		return err
	}

	now := s.now()
	s.presence.Set(userID, p, now)

	update := LocationUpdate{UserID: u.ID, Name: u.Name, Location: p, At: now}
	for _, fid := range friendIDs {
		s.hub.Publish(fid, update)
	}
	return nil
}

// NearbyFriends returns the user's online friends within radiusMeters of the
// user's own last known location, nearest first (ties broken by user ID so
// the order is deterministic). An offline user has no reference point, so the
// result is empty — not an error.
func (s *Service) NearbyFriends(userID string, radiusMeters float64) ([]NearbyFriend, error) {
	if radiusMeters <= 0 {
		return nil, ErrInvalidRadius
	}
	friendIDs, err := s.repo.Friends(userID)
	if err != nil {
		return nil, err
	}

	now := s.now()
	center, _, ok := s.presence.Get(userID, now)
	if !ok {
		return nil, nil
	}

	var results []NearbyFriend
	for _, fid := range friendIDs {
		p, at, ok := s.presence.Get(fid, now)
		if !ok {
			continue // offline: never reported or TTL expired
		}
		d := geo.DistanceMeters(center, p)
		if d > radiusMeters {
			continue
		}
		u, err := s.repo.Get(fid)
		if err != nil {
			continue
		}
		results = append(results, NearbyFriend{
			User:           u,
			Location:       p,
			DistanceMeters: d,
			UpdatedAt:      at,
		})
	}

	sort.Slice(results, func(i, j int) bool {
		if results[i].DistanceMeters != results[j].DistanceMeters {
			return results[i].DistanceMeters < results[j].DistanceMeters
		}
		return results[i].User.ID < results[j].User.ID
	})
	return results, nil
}

// Subscribe validates the user and subscribes to their update topic. The
// returned channel carries every friend's location updates; it is closed when
// cancel is called or when the subscriber falls too far behind (see pubsub).
func (s *Service) Subscribe(userID string) (<-chan LocationUpdate, func(), error) {
	if _, err := s.repo.Get(userID); err != nil {
		return nil, nil, err
	}
	ch, cancel := s.hub.Subscribe(userID)
	return ch, cancel, nil
}

// Location returns the user's own presence: last point, report time, and
// whether they are online. The error is only for unknown users.
func (s *Service) Location(userID string) (geo.Point, time.Time, bool, error) {
	if _, err := s.repo.Get(userID); err != nil {
		return geo.Point{}, time.Time{}, false, err
	}
	p, at, ok := s.presence.Get(userID, s.now())
	return p, at, ok, nil
}

// Users returns every user with their friend IDs, sorted by user ID. The
// sort is lexicographic, which matches numeric order only while IDs stay
// single-digit (the seeded set is "1".."6").
func (s *Service) Users() []Roster {
	users := s.repo.All()
	sort.Slice(users, func(i, j int) bool { return users[i].ID < users[j].ID })

	out := make([]Roster, 0, len(users))
	for _, u := range users {
		friendIDs, err := s.repo.Friends(u.ID)
		if err != nil {
			continue
		}
		out = append(out, Roster{User: u, FriendIDs: friendIDs})
	}
	return out
}
