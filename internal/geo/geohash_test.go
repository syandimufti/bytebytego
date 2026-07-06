package geo

import "testing"

func TestEncode(t *testing.T) {
	tests := []struct {
		name      string
		p         Point
		precision int
		want      string
	}{
		{
			// Canonical Wikipedia geohash example.
			name:      "wikipedia example",
			p:         Point{Lat: 57.64911, Lng: 10.40744},
			precision: 11,
			want:      "u4pruydqqvj",
		},
		{
			name:      "null island",
			p:         Point{Lat: 0, Lng: 0},
			precision: 6,
			want:      "s00000",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Encode(tt.p, tt.precision); got != tt.want {
				t.Fatalf("Encode(%v, %d) = %q, want %q", tt.p, tt.precision, got, tt.want)
			}
		})
	}
}

func TestEncodeIsPrefixStable(t *testing.T) {
	// A shorter geohash must be a prefix of a longer one for the same point.
	p := Point{Lat: 37.7749, Lng: -122.4194}
	long := Encode(p, 9)
	for n := 1; n <= 9; n++ {
		if got := Encode(p, n); got != long[:n] {
			t.Fatalf("Encode(p, %d) = %q, not a prefix of %q", n, got, long)
		}
	}
}

func TestAdjacentRoundTrip(t *testing.T) {
	// Stepping one cell over and back must return to the origin.
	hashes := []string{"u4pruyd", "9q8yy", "s0000", "dr5ru", "ezs42"}
	pairs := [][2]byte{{'e', 'w'}, {'w', 'e'}, {'n', 's'}, {'s', 'n'}}
	for _, h := range hashes {
		for _, pair := range pairs {
			if got := adjacent(adjacent(h, pair[0]), pair[1]); got != h {
				t.Errorf("adjacent(adjacent(%q,%c),%c) = %q, want %q",
					h, pair[0], pair[1], got, h)
			}
		}
	}
}

func TestNeighbors(t *testing.T) {
	center := "u4pruyd"
	got := Neighbors(center)

	if len(got) != 8 {
		t.Fatalf("Neighbors returned %d cells, want 8", len(got))
	}
	seen := map[string]bool{}
	for _, h := range got {
		if h == center {
			t.Errorf("neighbor %q equals the center cell", h)
		}
		if len(h) != len(center) {
			t.Errorf("neighbor %q has length %d, want %d", h, len(h), len(center))
		}
		if seen[h] {
			t.Errorf("duplicate neighbor %q", h)
		}
		seen[h] = true
	}
}
