package main

import (
	"fmt"
	"log"
	"os"

	"bytebytego/internal/geo"
	"bytebytego/internal/nearbyfriends/friends"
)

// seed loads six users around central Jakarta with a small friendship graph.
// Users and friendships go straight into the repository — in the book they
// belong to existing services, which is why there is no user-creation API —
// while initial locations go through the Service, the production write path.
//
// The graph deliberately includes stranger pairs (Andi–Eko, Andi–Fitri, …) so
// "a stranger's updates never reach you" is demoable, and Fitri's only friend
// Eko is ~9.3 km away — beyond the 8 km default radius — so her snapshot is
// empty while her stream still carries his updates.
func seed(repo *friends.MemRepository, svc *friends.Service) {
	users := []struct {
		user friends.User
		at   geo.Point // landmark noted per row
	}{
		{friends.User{ID: "1", Name: "Andi"}, geo.Point{Lat: -6.1754, Lng: 106.8272}},  // Monas
		{friends.User{ID: "2", Name: "Budi"}, geo.Point{Lat: -6.1702, Lng: 106.8311}},  // Istiqlal Mosque
		{friends.User{ID: "3", Name: "Citra"}, geo.Point{Lat: -6.1949, Lng: 106.8230}}, // Bundaran HI
		{friends.User{ID: "4", Name: "Dewi"}, geo.Point{Lat: -6.1872, Lng: 106.8238}},  // Sarinah
		{friends.User{ID: "5", Name: "Eko"}, geo.Point{Lat: -6.1352, Lng: 106.8133}},   // Kota Tua
		{friends.User{ID: "6", Name: "Fitri"}, geo.Point{Lat: -6.2185, Lng: 106.8022}}, // Gelora Bung Karno
	}
	friendships := [][2]string{
		{"1", "2"}, {"1", "3"}, {"2", "3"}, // downtown triangle
		{"3", "4"}, {"4", "5"}, {"5", "6"}, // a chain out to the strangers
	}

	for _, s := range users {
		if err := repo.Add(s.user); err != nil {
			log.Printf("nearbyfriends: seed user %q failed: %v", s.user.Name, err)
		}
	}
	for _, f := range friendships {
		if err := repo.Befriend(f[0], f[1]); err != nil {
			log.Printf("nearbyfriends: seed friendship %v failed: %v", f, err)
		}
	}
	for _, s := range users {
		if err := svc.UpdateLocation(s.user.ID, s.at); err != nil {
			log.Printf("nearbyfriends: seed location for %q failed: %v", s.user.Name, err)
		}
	}
	fmt.Fprintf(os.Stderr, "nearbyfriends: seeded %d users, %d friendships\n", len(users), len(friendships))
}
