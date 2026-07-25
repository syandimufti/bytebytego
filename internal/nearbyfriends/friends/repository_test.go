package friends

import (
	"errors"
	"reflect"
	"testing"
)

func TestAddDuplicate(t *testing.T) {
	r := NewMemRepository()
	if err := r.Add(User{ID: "1", Name: "Andi"}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := r.Add(User{ID: "1", Name: "Impostor"}); !errors.Is(err, ErrExists) {
		t.Fatalf("Add duplicate: err = %v, want ErrExists", err)
	}
}

func TestBefriendUnknownUser(t *testing.T) {
	r := NewMemRepository()
	r.Add(User{ID: "1"})
	if err := r.Befriend("1", "ghost"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Befriend unknown: err = %v, want ErrNotFound", err)
	}
	if err := r.Befriend("ghost", "1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Befriend from unknown: err = %v, want ErrNotFound", err)
	}
}

func TestBefriendSelf(t *testing.T) {
	r := NewMemRepository()
	r.Add(User{ID: "1"})
	if err := r.Befriend("1", "1"); err == nil {
		t.Fatal("Befriend self succeeded, want error")
	}
}

func TestBefriendSymmetricIdempotent(t *testing.T) {
	r := NewMemRepository()
	for _, id := range []string{"1", "2", "3"} {
		r.Add(User{ID: id})
	}
	if err := r.Befriend("1", "2"); err != nil {
		t.Fatalf("Befriend: %v", err)
	}
	if err := r.Befriend("2", "1"); err != nil { // reverse direction is idempotent
		t.Fatalf("Befriend again: %v", err)
	}
	r.Befriend("1", "3")

	got, err := r.Friends("1")
	if err != nil {
		t.Fatalf("Friends: %v", err)
	}
	if want := []string{"2", "3"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Friends(1) = %v, want %v (sorted, no duplicates)", got, want)
	}
	if got, _ := r.Friends("2"); !reflect.DeepEqual(got, []string{"1"}) {
		t.Fatalf("Friends(2) = %v, want [1] (symmetric)", got)
	}
}

func TestFriendsUnknownUser(t *testing.T) {
	r := NewMemRepository()
	if _, err := r.Friends("ghost"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Friends unknown: err = %v, want ErrNotFound", err)
	}
}

func TestFriendsReturnsCopy(t *testing.T) {
	r := NewMemRepository()
	r.Add(User{ID: "1"})
	r.Add(User{ID: "2"})
	r.Befriend("1", "2")

	got, _ := r.Friends("1")
	got[0] = "corrupted"

	again, _ := r.Friends("1")
	if !reflect.DeepEqual(again, []string{"2"}) {
		t.Fatalf("mutating a Friends result corrupted the repository: %v", again)
	}
}
