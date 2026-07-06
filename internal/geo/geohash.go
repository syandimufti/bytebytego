package geo

import "strings"

// base32 is the geohash alphabet (note: no a, i, l, o).
const base32 = "0123456789bcdefghjkmnpqrstuvwxyz"

// bits holds the bit masks applied while building each 5-bit base32 char.
var bits = [5]int{16, 8, 4, 2, 1}

// Encode returns the geohash of p at the given precision (number of characters).
// Longitude and latitude bits are interleaved, longitude first, bisecting the
// coordinate ranges one bit at a time.
func Encode(p Point, precision int) string {
	latMin, latMax := -90.0, 90.0
	lngMin, lngMax := -180.0, 180.0

	var hash strings.Builder
	hash.Grow(precision)

	even := true // even bit position encodes longitude
	bit, ch := 0, 0

	for hash.Len() < precision {
		if even {
			mid := (lngMin + lngMax) / 2
			if p.Lng >= mid {
				ch |= bits[bit]
				lngMin = mid
			} else {
				lngMax = mid
			}
		} else {
			mid := (latMin + latMax) / 2
			if p.Lat >= mid {
				ch |= bits[bit]
				latMin = mid
			} else {
				latMax = mid
			}
		}

		even = !even
		if bit < 4 {
			bit++
		} else {
			hash.WriteByte(base32[ch])
			bit, ch = 0, 0
		}
	}
	return hash.String()
}

// Lookup tables for the adjacent-cell algorithm. Each entry is indexed by
// parity (0 = even-length hash, 1 = odd-length hash). Directions: n/s/e/w.
var (
	ghNeighbor = map[byte][2]string{
		'n': {"p0r21436x8zb9dcf5h7kjnmqesgutwvy", "bc01fg45238967deuvhjyznpkmstqrwx"},
		's': {"14365h7k9dcfesgujnmqp0r2twvyx8zb", "238967debc01fg45kmstqrwxuvhjyznp"},
		'e': {"bc01fg45238967deuvhjyznpkmstqrwx", "p0r21436x8zb9dcf5h7kjnmqesgutwvy"},
		'w': {"238967debc01fg45kmstqrwxuvhjyznp", "14365h7k9dcfesgujnmqp0r2twvyx8zb"},
	}
	ghBorder = map[byte][2]string{
		'n': {"prxz", "bcfguvyz"},
		's': {"028b", "0145hjnp"},
		'e': {"bcfguvyz", "prxz"},
		'w': {"0145hjnp", "028b"},
	}
)

// adjacent returns the geohash cell bordering hash in direction dir (n/s/e/w).
func adjacent(hash string, dir byte) string {
	if hash == "" {
		return ""
	}
	hash = strings.ToLower(hash)
	last := hash[len(hash)-1]
	parity := len(hash) % 2
	base := hash[:len(hash)-1]

	if strings.IndexByte(ghBorder[dir][parity], last) != -1 {
		base = adjacent(base, dir)
	}
	idx := strings.IndexByte(ghNeighbor[dir][parity], last)
	return base + string(base32[idx])
}

// Neighbors returns the 8 geohash cells surrounding hash (N, S, E, W and the
// four diagonals). A point near a cell boundary can have matches in a
// bordering cell, so proximity search must scan the neighbors too.
func Neighbors(hash string) []string {
	n := adjacent(hash, 'n')
	s := adjacent(hash, 's')
	e := adjacent(hash, 'e')
	w := adjacent(hash, 'w')
	return []string{
		n, s, e, w,
		adjacent(n, 'e'), adjacent(n, 'w'),
		adjacent(s, 'e'), adjacent(s, 'w'),
	}
}
