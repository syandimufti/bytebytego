package geo

import (
	"math"
	"testing"
)

func TestDistanceMeters(t *testing.T) {
	tests := []struct {
		name   string
		a, b   Point
		want   float64 // meters
		tolPct float64 // allowed error as a fraction of want
	}{
		{
			name:   "same point is zero",
			a:      Point{37.7749, -122.4194},
			b:      Point{37.7749, -122.4194},
			want:   0,
			tolPct: 0, // exact
		},
		{
			name:   "san francisco to los angeles ~559km",
			a:      Point{37.7749, -122.4194},
			b:      Point{34.0522, -118.2437},
			want:   559000,
			tolPct: 0.01,
		},
		{
			name:   "new york to london ~5570km",
			a:      Point{40.7128, -74.0060},
			b:      Point{51.5074, -0.1278},
			want:   5570000,
			tolPct: 0.01,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DistanceMeters(tt.a, tt.b)
			if tt.want == 0 {
				if got != 0 {
					t.Fatalf("DistanceMeters = %v, want 0", got)
				}
				return
			}
			if diff := math.Abs(got - tt.want); diff > tt.want*tt.tolPct {
				t.Fatalf("DistanceMeters = %.0f m, want %.0f m (±%.0f%%)",
					got, tt.want, tt.tolPct*100)
			}
		})
	}
}

func TestDistanceSymmetric(t *testing.T) {
	a := Point{37.7749, -122.4194}
	b := Point{34.0522, -118.2437}
	if DistanceMeters(a, b) != DistanceMeters(b, a) {
		t.Fatal("DistanceMeters is not symmetric")
	}
}

func TestPointValid(t *testing.T) {
	tests := []struct {
		p    Point
		want bool
	}{
		{Point{0, 0}, true},
		{Point{90, 180}, true},
		{Point{-90, -180}, true},
		{Point{90.1, 0}, false},
		{Point{0, 180.1}, false},
		{Point{-91, 0}, false},
	}
	for _, tt := range tests {
		if got := tt.p.Valid(); got != tt.want {
			t.Errorf("Point%v.Valid() = %v, want %v", tt.p, got, tt.want)
		}
	}
}
