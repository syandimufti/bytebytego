package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bytebytego/internal/nearbyfriends/friends"
	"bytebytego/internal/nearbyfriends/presence"
	"bytebytego/internal/nearbyfriends/pubsub"
)

const testDefaultRadius = 8000

// newTestServer wires a real Service over four users: 1 (Andi) is friends
// with 2 (Budi) and 3 (Citra); 4 (Dodi) is a stranger to everyone.
func newTestServer(t *testing.T) *Server {
	t.Helper()
	repo := friends.NewMemRepository()
	users := []friends.User{
		{ID: "1", Name: "Andi"},
		{ID: "2", Name: "Budi"},
		{ID: "3", Name: "Citra"},
		{ID: "4", Name: "Dodi"},
	}
	for _, u := range users {
		if err := repo.Add(u); err != nil {
			t.Fatalf("seed %s: %v", u.ID, err)
		}
	}
	for _, e := range [][2]string{{"1", "2"}, {"1", "3"}} {
		if err := repo.Befriend(e[0], e[1]); err != nil {
			t.Fatalf("befriend %v: %v", e, err)
		}
	}
	svc := friends.NewService(repo, presence.NewCache(10*time.Minute), pubsub.NewHub[friends.LocationUpdate]())
	return NewServer(svc, testDefaultRadius)
}

// do executes a request against the server and returns the recorder.
func do(t *testing.T, srv *Server, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, target, nil)
	} else {
		r = httptest.NewRequest(method, target, strings.NewReader(body))
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, r)
	return rec
}

// putLocation reports a location and asserts the 204.
func putLocation(t *testing.T, srv *Server, id, body string) {
	t.Helper()
	rec := do(t, srv, http.MethodPut, "/v1/users/"+id+"/location", body)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("PUT location for %s returned %d: %s", id, rec.Code, rec.Body.String())
	}
}

func TestUsersRoster(t *testing.T) {
	srv := newTestServer(t)

	rec := do(t, srv, http.MethodGet, "/v1/users", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("roster returned %d: %s", rec.Code, rec.Body.String())
	}
	var resp usersResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode roster: %v", err)
	}
	if resp.Total != 4 || len(resp.Users) != 4 {
		t.Fatalf("roster total = %d (%d users), want 4", resp.Total, len(resp.Users))
	}
	for i, want := range []string{"1", "2", "3", "4"} {
		if resp.Users[i].ID != want {
			t.Fatalf("roster order = %+v, want sorted by ID", resp.Users)
		}
	}
	if got := resp.Users[0].FriendIDs; len(got) != 2 || got[0] != "2" || got[1] != "3" {
		t.Errorf("friend_ids for 1 = %v, want [2 3]", got)
	}
	// A friendless user's list serializes as [], not null.
	if !strings.Contains(rec.Body.String(), `"friend_ids":[]`) {
		t.Errorf("roster body lacks empty friend_ids array: %s", rec.Body.String())
	}
}

func TestUpdateLocationThenSnapshot(t *testing.T) {
	srv := newTestServer(t)

	putLocation(t, srv, "1", `{"latitude":-6.1754,"longitude":106.8272}`) // Monas
	putLocation(t, srv, "2", `{"latitude":-6.1702,"longitude":106.8311}`) // ~0.7 km away
	putLocation(t, srv, "4", `{"latitude":-6.1760,"longitude":106.8270}`) // stranger, right next to 1

	rec := do(t, srv, http.MethodGet, "/v1/users/1/nearby-friends", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot returned %d: %s", rec.Code, rec.Body.String())
	}
	var resp nearbyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if resp.Self == nil || resp.Self.Latitude != -6.1754 {
		t.Fatalf("self = %+v, want the reported location", resp.Self)
	}
	if resp.RadiusMeters != testDefaultRadius {
		t.Errorf("radius_meters = %v, want the server default %v", resp.RadiusMeters, testDefaultRadius)
	}
	// Friend 2 is present; friend 3 is offline; stranger 4 is absent no matter
	// how close it stands.
	if resp.Total != 1 || len(resp.Friends) != 1 || resp.Friends[0].ID != "2" {
		t.Fatalf("snapshot friends = %+v, want just user 2", resp.Friends)
	}
	f := resp.Friends[0]
	if f.Name != "Budi" || f.DistanceMeters < 500 || f.DistanceMeters > 900 {
		t.Errorf("friend row = %+v, want Budi ~700m away", f)
	}
	if f.UpdatedAt.IsZero() {
		t.Error("friend updated_at is zero")
	}

	// A tiny radius filters the friend out (still 200, empty result).
	rec = do(t, srv, http.MethodGet, "/v1/users/1/nearby-friends?radius=100", "")
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if rec.Code != http.StatusOK || resp.Total != 0 {
		t.Fatalf("radius=100: code %d total %d, want 200 with 0", rec.Code, resp.Total)
	}
	if resp.RadiusMeters != 100 {
		t.Errorf("radius_meters = %v, want the requested 100", resp.RadiusMeters)
	}

	// A second friend comes online farther out: nearest-first ordering.
	putLocation(t, srv, "3", `{"latitude":-6.1949,"longitude":106.8230}`) // ~2.2 km
	rec = do(t, srv, http.MethodGet, "/v1/users/1/nearby-friends", "")
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp.Total != 2 || resp.Friends[0].ID != "2" || resp.Friends[1].ID != "3" {
		t.Fatalf("snapshot = %+v, want 2 (near) then 3 (far)", resp.Friends)
	}
}

func TestSnapshotOfflineSelf(t *testing.T) {
	srv := newTestServer(t)

	rec := do(t, srv, http.MethodGet, "/v1/users/1/nearby-friends", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot returned %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"self":null`) {
		t.Errorf("offline self should serialize as null: %s", body)
	}
	if !strings.Contains(body, `"friends":[]`) {
		t.Errorf("empty result should serialize as [], not null: %s", body)
	}
}

func TestValidation(t *testing.T) {
	srv := newTestServer(t)

	tests := []struct {
		name       string
		method     string
		target     string
		body       string
		wantStatus int
	}{
		{"put unknown user", http.MethodPut, "/v1/users/ghost/location", `{"latitude":0,"longitude":0}`, http.StatusNotFound},
		{"snapshot unknown user", http.MethodGet, "/v1/users/ghost/nearby-friends", "", http.StatusNotFound},
		{"put bad latitude", http.MethodPut, "/v1/users/1/location", `{"latitude":200,"longitude":0}`, http.StatusBadRequest},
		{"put malformed json", http.MethodPut, "/v1/users/1/location", `{"latitude":`, http.StatusBadRequest},
		{"put unknown field", http.MethodPut, "/v1/users/1/location", `{"latitude":0,"longitude":0,"speed":12}`, http.StatusBadRequest},
		{"radius not a number", http.MethodGet, "/v1/users/1/nearby-friends?radius=abc", "", http.StatusBadRequest},
		{"radius negative", http.MethodGet, "/v1/users/1/nearby-friends?radius=-5", "", http.StatusBadRequest},
		{"radius zero", http.MethodGet, "/v1/users/1/nearby-friends?radius=0", "", http.StatusBadRequest},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(t, srv, tt.method, tt.target, tt.body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("%s %s returned %d, want %d: %s",
					tt.method, tt.target, rec.Code, tt.wantStatus, rec.Body.String())
			}
			var errBody map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil || errBody["error"] == "" {
				t.Errorf("error body = %s, want {\"error\": ...}", rec.Body.String())
			}
		})
	}
}
