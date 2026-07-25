package business

import (
	"errors"
	"testing"

	"bytebytego/internal/geo"
	"bytebytego/internal/proximity/spatial"
)

func newTestService() *Service {
	return NewService(NewMemRepository(), spatial.NewGeohashIndex())
}

func mustCreate(t *testing.T, s *Service, name string, lat, lng float64) Business {
	t.Helper()
	b, err := s.Create(Business{Name: name, Location: geo.Point{Lat: lat, Lng: lng}})
	if err != nil {
		t.Fatalf("Create(%s): %v", name, err)
	}
	return b
}

func TestCreateAssignsIDAndPersists(t *testing.T) {
	s := newTestService()
	b := mustCreate(t, s, "Ferry Building", 37.7955, -122.3937)

	if b.ID == "" {
		t.Fatal("Create did not assign an ID")
	}
	got, err := s.Get(b.ID)
	if err != nil {
		t.Fatalf("Get after Create: %v", err)
	}
	if got.Name != "Ferry Building" {
		t.Errorf("Get returned name %q, want %q", got.Name, "Ferry Building")
	}
}

func TestCreateRejectsInvalidLocation(t *testing.T) {
	s := newTestService()
	_, err := s.Create(Business{Name: "bad", Location: geo.Point{Lat: 200, Lng: 0}})
	if !errors.Is(err, ErrInvalidLocation) {
		t.Fatalf("Create with bad location err = %v, want ErrInvalidLocation", err)
	}
}

func TestGetMissing(t *testing.T) {
	s := newTestService()
	if _, err := s.Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get missing err = %v, want ErrNotFound", err)
	}
}

func TestUpdateMovesInIndex(t *testing.T) {
	s := newTestService()
	b := mustCreate(t, s, "Mover", 34.0522, -118.2437) // LA

	b.Location = geo.Point{Lat: 37.7900, Lng: -122.4000} // move to SF
	if _, err := s.Update(b.ID, b); err != nil {
		t.Fatalf("Update: %v", err)
	}

	// Found at new SF location...
	res, _ := s.Search(geo.Point{Lat: 37.7900, Lng: -122.4000}, 1000, 0)
	if len(res) != 1 || res[0].Business.ID != b.ID {
		t.Errorf("expected mover at new SF location, got %+v", res)
	}
	// ...and gone from old LA location.
	res, _ = s.Search(geo.Point{Lat: 34.0522, Lng: -118.2437}, 1000, 0)
	if len(res) != 0 {
		t.Errorf("expected nothing at old LA location, got %+v", res)
	}
}

func TestUpdateMissing(t *testing.T) {
	s := newTestService()
	_, err := s.Update("nope", Business{Location: geo.Point{Lat: 1, Lng: 1}})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update missing err = %v, want ErrNotFound", err)
	}
}

func TestDeleteRemovesEverywhere(t *testing.T) {
	s := newTestService()
	b := mustCreate(t, s, "Temp", 37.7955, -122.3937)

	if err := s.Delete(b.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := s.Get(b.ID); !errors.Is(err, ErrNotFound) {
		t.Error("business still in repository after delete")
	}
	res, _ := s.Search(b.Location, 1000, 0)
	if len(res) != 0 {
		t.Errorf("business still findable after delete: %+v", res)
	}
}

func TestSearchOrdersByDistanceAndFilters(t *testing.T) {
	s := newTestService()
	center := geo.Point{Lat: 37.7900, Lng: -122.4000}

	near := mustCreate(t, s, "Near", 37.7905, -122.4005) // ~70m
	mid := mustCreate(t, s, "Mid", 37.7955, -122.3937)   // ~800m
	mustCreate(t, s, "Far", 34.0522, -118.2437)          // LA, way out

	res, err := s.Search(center, 2000, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res) != 2 {
		t.Fatalf("expected 2 in-radius results, got %d: %+v", len(res), res)
	}
	if res[0].Business.ID != near.ID || res[1].Business.ID != mid.ID {
		t.Errorf("results not ordered nearest-first: got %s then %s",
			res[0].Business.Name, res[1].Business.Name)
	}
	if res[0].DistanceMeters > res[1].DistanceMeters {
		t.Error("distances not ascending")
	}
}

func TestSearchLimit(t *testing.T) {
	s := newTestService()
	center := geo.Point{Lat: 37.7900, Lng: -122.4000}
	mustCreate(t, s, "A", 37.7901, -122.4001)
	mustCreate(t, s, "B", 37.7902, -122.4002)
	mustCreate(t, s, "C", 37.7903, -122.4003)

	res, _ := s.Search(center, 5000, 2)
	if len(res) != 2 {
		t.Fatalf("limit=2 returned %d results", len(res))
	}
}

func TestSearchInvalid(t *testing.T) {
	s := newTestService()
	if _, err := s.Search(geo.Point{Lat: 0, Lng: 0}, 0, 0); !errors.Is(err, ErrInvalidSearch) {
		t.Errorf("zero radius should be ErrInvalidSearch, got %v", err)
	}
	if _, err := s.Search(geo.Point{Lat: 999, Lng: 0}, 100, 0); !errors.Is(err, ErrInvalidSearch) {
		t.Errorf("bad center should be ErrInvalidSearch, got %v", err)
	}
}
