package friends

import (
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"bytebytego/internal/geo"
	"bytebytego/internal/nearbyfriends/presence"
	"bytebytego/internal/nearbyfriends/pubsub"
)

var t0 = time.Date(2026, 7, 25, 10, 0, 0, 0, time.UTC)

const testTTL = 10 * time.Minute

// testService wires a Service against a fake clock. Move time by reassigning
// *clock; the Service reads it on every call.
func newTestService(t *testing.T, userIDs []string, edges [][2]string) (*Service, *time.Time) {
	t.Helper()
	repo := NewMemRepository()
	for _, id := range userIDs {
		if err := repo.Add(User{ID: id, Name: "user-" + id}); err != nil {
			t.Fatalf("Add %s: %v", id, err)
		}
	}
	for _, e := range edges {
		if err := repo.Befriend(e[0], e[1]); err != nil {
			t.Fatalf("Befriend %v: %v", e, err)
		}
	}
	clock := t0
	svc := NewService(repo, presence.NewCache(testTTL), pubsub.NewHub[LocationUpdate]())
	svc.now = func() time.Time { return clock }
	return svc, &clock
}

// recvNow does a non-blocking receive; Publish finishes buffered delivery
// before returning, so absence is checkable without sleeping.
func recvNow(t *testing.T, ch <-chan LocationUpdate) (LocationUpdate, bool) {
	t.Helper()
	select {
	case u := <-ch:
		return u, true
	default:
		return LocationUpdate{}, false
	}
}

// TestUpdateLocationFanout is the roadmap's first mandate: a friend's
// subscriber channel receives the update and a stranger's does not.
func TestUpdateLocationFanout(t *testing.T) {
	svc, _ := newTestService(t, []string{"a", "b", "c"}, [][2]string{{"a", "b"}})

	chSelf, cancelSelf, _ := svc.Subscribe("a")
	defer cancelSelf()
	chFriend, cancelFriend, err := svc.Subscribe("b")
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	defer cancelFriend()
	chStranger, cancelStranger, _ := svc.Subscribe("c")
	defer cancelStranger()

	p := geo.Point{Lat: -6.1754, Lng: 106.8272}
	if err := svc.UpdateLocation("a", p); err != nil {
		t.Fatalf("UpdateLocation: %v", err)
	}

	got, ok := recvNow(t, chFriend)
	if !ok {
		t.Fatal("friend's channel received nothing")
	}
	want := LocationUpdate{UserID: "a", Name: "user-a", Location: p, At: t0}
	if got != want {
		t.Fatalf("friend received %+v, want %+v", got, want)
	}

	if u, ok := recvNow(t, chStranger); ok {
		t.Fatalf("stranger received %+v, want nothing", u)
	}
	if u, ok := recvNow(t, chSelf); ok {
		t.Fatalf("publisher's own channel received %+v, want nothing (no self-echo)", u)
	}
}

// bruteForceNearby recomputes the snapshot the obvious way: scan the
// friendship graph against the presence cache with exact distances.
func bruteForceNearby(svc *Service, userID string, radius float64, now time.Time) []NearbyFriend {
	center, _, ok := svc.presence.Get(userID, now)
	if !ok {
		return nil
	}
	friendIDs, _ := svc.repo.Friends(userID)
	var out []NearbyFriend
	for _, fid := range friendIDs {
		p, at, ok := svc.presence.Get(fid, now)
		if !ok {
			continue
		}
		d := geo.DistanceMeters(center, p)
		if d > radius {
			continue
		}
		u, _ := svc.repo.Get(fid)
		out = append(out, NearbyFriend{User: u, Location: p, DistanceMeters: d, UpdatedAt: at})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].DistanceMeters != out[j].DistanceMeters {
			return out[i].DistanceMeters < out[j].DistanceMeters
		}
		return out[i].User.ID < out[j].User.ID
	})
	return out
}

// TestNearbyFriendsMatchesBruteForce is the roadmap's second mandate: the
// snapshot equals a brute-force scan of cache × friendship graph.
func TestNearbyFriendsMatchesBruteForce(t *testing.T) {
	ids := []string{"1", "2", "3", "4", "5", "6", "7", "8"}
	edges := [][2]string{
		{"1", "2"}, {"1", "3"}, {"1", "4"}, {"1", "5"}, {"1", "6"}, {"1", "7"},
		{"2", "3"}, {"4", "5"}, {"6", "8"},
	}
	svc, clock := newTestService(t, ids, edges)

	// Mixed presence states around Jakarta: 8 never reports at all.
	svc.UpdateLocation("1", geo.Point{Lat: -6.1754, Lng: 106.8272}) // center (Monas)
	svc.UpdateLocation("2", geo.Point{Lat: -6.1702, Lng: 106.8311}) // ~0.7 km
	svc.UpdateLocation("3", geo.Point{Lat: -6.1949, Lng: 106.8230}) // ~2.2 km
	svc.UpdateLocation("4", geo.Point{Lat: -6.1352, Lng: 106.8133}) // ~4.7 km
	svc.UpdateLocation("5", geo.Point{Lat: -6.2185, Lng: 106.8022}) // ~5.5 km
	svc.UpdateLocation("6", geo.Point{Lat: -6.1200, Lng: 106.1500}) // ~75 km (far)

	// 3 reported long ago: expire it, then refresh everyone else implicitly by
	// re-reporting 1 (the center must stay fresh).
	*clock = t0.Add(testTTL + time.Minute)
	svc.UpdateLocation("1", geo.Point{Lat: -6.1754, Lng: 106.8272})
	svc.UpdateLocation("2", geo.Point{Lat: -6.1702, Lng: 106.8311})
	svc.UpdateLocation("4", geo.Point{Lat: -6.1400, Lng: 106.8200})
	svc.UpdateLocation("6", geo.Point{Lat: -6.1200, Lng: 106.1500})
	// now: 2, 4, 6 fresh; 3, 5 expired; 7, 8 never reported.

	for _, radius := range []float64{500, 1000, 5000, 8000, 100000} {
		got, err := svc.NearbyFriends("1", radius)
		if err != nil {
			t.Fatalf("radius %.0f: %v", radius, err)
		}
		want := bruteForceNearby(svc, "1", radius, *clock)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("radius %.0f:\n got  %+v\n want %+v", radius, got, want)
		}
	}
}

// TestTTLDropsUser is the roadmap's third mandate: advancing the fake clock
// past the TTL drops a user from the snapshot.
func TestTTLDropsUser(t *testing.T) {
	svc, clock := newTestService(t, []string{"a", "b"}, [][2]string{{"a", "b"}})

	monas := geo.Point{Lat: -6.1754, Lng: 106.8272}
	svc.UpdateLocation("b", geo.Point{Lat: -6.1702, Lng: 106.8311}) // t0

	*clock = t0.Add(9 * time.Minute)
	svc.UpdateLocation("a", monas)

	got, _ := svc.NearbyFriends("a", 8000)
	if len(got) != 1 || got[0].User.ID != "b" {
		t.Fatalf("before expiry: snapshot = %+v, want just b", got)
	}

	// t0+10m30s: a's report (t0+9m) is fresh, b's (t0) is past the 10m TTL.
	*clock = t0.Add(10*time.Minute + 30*time.Second)
	got, _ = svc.NearbyFriends("a", 8000)
	if len(got) != 0 {
		t.Fatalf("after expiry: snapshot = %+v, want empty", got)
	}

	// b reports again and reappears.
	svc.UpdateLocation("b", geo.Point{Lat: -6.1702, Lng: 106.8311})
	got, _ = svc.NearbyFriends("a", 8000)
	if len(got) != 1 || got[0].User.ID != "b" {
		t.Fatalf("after b re-reports: snapshot = %+v, want just b", got)
	}
}

func TestNearbyFriendsSelfOffline(t *testing.T) {
	svc, _ := newTestService(t, []string{"a", "b"}, [][2]string{{"a", "b"}})
	svc.UpdateLocation("b", geo.Point{Lat: -6.17, Lng: 106.83})

	got, err := svc.NearbyFriends("a", 8000) // a never reported
	if err != nil {
		t.Fatalf("NearbyFriends: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("offline self: snapshot = %+v, want empty", got)
	}
}

func TestNearbyFriendsSortedNearestFirst(t *testing.T) {
	svc, _ := newTestService(t, []string{"a", "b", "c"},
		[][2]string{{"a", "b"}, {"a", "c"}})

	svc.UpdateLocation("a", geo.Point{Lat: -6.1754, Lng: 106.8272}) // Monas
	svc.UpdateLocation("c", geo.Point{Lat: -6.1702, Lng: 106.8311}) // nearer
	svc.UpdateLocation("b", geo.Point{Lat: -6.1949, Lng: 106.8230}) // farther

	got, err := svc.NearbyFriends("a", 8000)
	if err != nil {
		t.Fatalf("NearbyFriends: %v", err)
	}
	if len(got) != 2 || got[0].User.ID != "c" || got[1].User.ID != "b" {
		t.Fatalf("order = %+v, want c (nearest) then b", got)
	}
	if got[0].DistanceMeters >= got[1].DistanceMeters {
		t.Fatalf("distances not ascending: %f then %f",
			got[0].DistanceMeters, got[1].DistanceMeters)
	}
}

func TestServiceErrors(t *testing.T) {
	svc, _ := newTestService(t, []string{"a"}, nil)
	valid := geo.Point{Lat: 0, Lng: 0}

	if err := svc.UpdateLocation("ghost", valid); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateLocation unknown user: err = %v, want ErrNotFound", err)
	}
	if err := svc.UpdateLocation("a", geo.Point{Lat: 91, Lng: 0}); !errors.Is(err, ErrInvalidLocation) {
		t.Errorf("UpdateLocation bad point: err = %v, want ErrInvalidLocation", err)
	}
	if _, err := svc.NearbyFriends("ghost", 100); !errors.Is(err, ErrNotFound) {
		t.Errorf("NearbyFriends unknown user: err = %v, want ErrNotFound", err)
	}
	if _, err := svc.NearbyFriends("a", 0); !errors.Is(err, ErrInvalidRadius) {
		t.Errorf("NearbyFriends radius 0: err = %v, want ErrInvalidRadius", err)
	}
	if _, err := svc.NearbyFriends("a", -1); !errors.Is(err, ErrInvalidRadius) {
		t.Errorf("NearbyFriends radius -1: err = %v, want ErrInvalidRadius", err)
	}
	if _, _, err := svc.Subscribe("ghost"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Subscribe unknown user: err = %v, want ErrNotFound", err)
	}
	if _, _, _, err := svc.Location("ghost"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Location unknown user: err = %v, want ErrNotFound", err)
	}
}

func TestLocationSelf(t *testing.T) {
	svc, clock := newTestService(t, []string{"a"}, nil)

	if _, _, online, err := svc.Location("a"); err != nil || online {
		t.Fatalf("before reporting: online = %v, err = %v; want offline, nil", online, err)
	}

	p := geo.Point{Lat: -6.2, Lng: 106.8}
	svc.UpdateLocation("a", p)
	got, at, online, err := svc.Location("a")
	if err != nil || !online || got != p || !at.Equal(t0) {
		t.Fatalf("Location = (%v, %v, %v, %v), want (%v, %v, true, nil)", got, at, online, err, p, t0)
	}

	*clock = t0.Add(testTTL + time.Minute)
	if _, _, online, _ := svc.Location("a"); online {
		t.Fatal("after TTL: still online")
	}
}

func TestUsersRoster(t *testing.T) {
	svc, _ := newTestService(t, []string{"2", "1", "3"}, [][2]string{{"2", "1"}, {"2", "3"}})

	got := svc.Users()
	if len(got) != 3 {
		t.Fatalf("Users returned %d rosters, want 3", len(got))
	}
	for i, want := range []string{"1", "2", "3"} {
		if got[i].User.ID != want {
			t.Fatalf("roster order = [%s %s %s], want sorted by ID",
				got[0].User.ID, got[1].User.ID, got[2].User.ID)
		}
	}
	if !reflect.DeepEqual(got[1].FriendIDs, []string{"1", "3"}) {
		t.Fatalf("roster friend IDs = %v, want [1 3]", got[1].FriendIDs)
	}
	if !reflect.DeepEqual(got[0].FriendIDs, []string{"2"}) {
		t.Fatalf("roster friend IDs for 1 = %v, want [2]", got[0].FriendIDs)
	}
}
