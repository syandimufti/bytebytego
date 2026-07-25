package main

import (
	"fmt"
	"log"
	"os"

	"bytebytego/internal/geo"
	"bytebytego/internal/proximity/business"
)

// seed loads 100 Jakarta businesses so the API returns data out of the box.
// Businesses are created in order, so they receive IDs "1".."N"; the first ten
// (Monas..Ancol) keep their historical IDs — docs and examples rely on Monas
// being ID "1".
func seed(svc *business.Service) {
	sample := []business.Business{
		{Name: "Monas", City: "Jakarta", Location: geo.Point{Lat: -6.1754, Lng: 106.8272}},
		{Name: "Istiqlal Mosque", City: "Jakarta", Location: geo.Point{Lat: -6.1702, Lng: 106.8311}},
		{Name: "Jakarta Cathedral", City: "Jakarta", Location: geo.Point{Lat: -6.1692, Lng: 106.8330}},
		{Name: "National Museum", City: "Jakarta", Location: geo.Point{Lat: -6.1764, Lng: 106.8213}},
		{Name: "Sarinah", City: "Jakarta", Location: geo.Point{Lat: -6.1872, Lng: 106.8238}},
		{Name: "Plaza Indonesia", City: "Jakarta", Location: geo.Point{Lat: -6.1933, Lng: 106.8217}},
		{Name: "Grand Indonesia", City: "Jakarta", Location: geo.Point{Lat: -6.1952, Lng: 106.8207}},
		{Name: "Kota Tua", City: "Jakarta", Location: geo.Point{Lat: -6.1352, Lng: 106.8133}},
		{Name: "Gelora Bung Karno Stadium", City: "Jakarta", Location: geo.Point{Lat: -6.2185, Lng: 106.8022}},
		{Name: "Ancol Dreamland", City: "Jakarta", Location: geo.Point{Lat: -6.1264, Lng: 106.8306}},

		// Central Jakarta — Gambir, Pasar Baru, Thamrin, Menteng, Senen.
		{Name: "Gambir Station", City: "Jakarta", Location: geo.Point{Lat: -6.1767, Lng: 106.8306}},
		{Name: "Galeri Nasional Indonesia", City: "Jakarta", Location: geo.Point{Lat: -6.1768, Lng: 106.8310}},
		{Name: "Gereja Immanuel", City: "Jakarta", Location: geo.Point{Lat: -6.1745, Lng: 106.8322}},
		{Name: "Lapangan Banteng", City: "Jakarta", Location: geo.Point{Lat: -6.1703, Lng: 106.8352}},
		{Name: "Hotel Borobudur", City: "Jakarta", Location: geo.Point{Lat: -6.1703, Lng: 106.8367}},
		{Name: "Gedung Kesenian Jakarta", City: "Jakarta", Location: geo.Point{Lat: -6.1668, Lng: 106.8351}},
		{Name: "Pasar Baru", City: "Jakarta", Location: geo.Point{Lat: -6.1645, Lng: 106.8347}},
		{Name: "Museum Taman Prasasti", City: "Jakarta", Location: geo.Point{Lat: -6.1712, Lng: 106.8158}},
		{Name: "Bundaran HI", City: "Jakarta", Location: geo.Point{Lat: -6.1949, Lng: 106.8230}},
		{Name: "Hotel Indonesia Kempinski", City: "Jakarta", Location: geo.Point{Lat: -6.1946, Lng: 106.8225}},
		{Name: "Thamrin City", City: "Jakarta", Location: geo.Point{Lat: -6.1932, Lng: 106.8180}},
		{Name: "Tanah Abang Market", City: "Jakarta", Location: geo.Point{Lat: -6.1861, Lng: 106.8113}},
		{Name: "Museum Tekstil", City: "Jakarta", Location: geo.Point{Lat: -6.1885, Lng: 106.8095}},
		{Name: "Taman Menteng", City: "Jakarta", Location: geo.Point{Lat: -6.1963, Lng: 106.8296}},
		{Name: "Taman Suropati", City: "Jakarta", Location: geo.Point{Lat: -6.1994, Lng: 106.8323}},
		{Name: "Taman Ismail Marzuki", City: "Jakarta", Location: geo.Point{Lat: -6.1902, Lng: 106.8394}},
		{Name: "Metropole XXI", City: "Jakarta", Location: geo.Point{Lat: -6.1937, Lng: 106.8397}},
		{Name: "Tugu Proklamasi", City: "Jakarta", Location: geo.Point{Lat: -6.2003, Lng: 106.8419}},
		{Name: "Pasar Senen", City: "Jakarta", Location: geo.Point{Lat: -6.1772, Lng: 106.8437}},
		{Name: "Museum Kebangkitan Nasional", City: "Jakarta", Location: geo.Point{Lat: -6.1852, Lng: 106.8398}},
		{Name: "Museum Sumpah Pemuda", City: "Jakarta", Location: geo.Point{Lat: -6.1840, Lng: 106.8413}},
		{Name: "Universitas Indonesia Salemba", City: "Jakarta", Location: geo.Point{Lat: -6.1976, Lng: 106.8503}},
		{Name: "JIExpo Kemayoran", City: "Jakarta", Location: geo.Point{Lat: -6.1466, Lng: 106.8514}},
		{Name: "ITC Cempaka Mas", City: "Jakarta", Location: geo.Point{Lat: -6.1652, Lng: 106.8772}},

		// Old Town and North Jakarta — Kota, Glodok, Ancol, Pluit, PIK, Kelapa Gading.
		{Name: "Fatahillah Museum", City: "Jakarta", Location: geo.Point{Lat: -6.1352, Lng: 106.8146}},
		{Name: "Wayang Museum", City: "Jakarta", Location: geo.Point{Lat: -6.1349, Lng: 106.8127}},
		{Name: "Cafe Batavia", City: "Jakarta", Location: geo.Point{Lat: -6.1345, Lng: 106.8128}},
		{Name: "Museum Bank Indonesia", City: "Jakarta", Location: geo.Point{Lat: -6.1372, Lng: 106.8129}},
		{Name: "Jakarta Kota Station", City: "Jakarta", Location: geo.Point{Lat: -6.1376, Lng: 106.8148}},
		{Name: "Sunda Kelapa Harbor", City: "Jakarta", Location: geo.Point{Lat: -6.1277, Lng: 106.8080}},
		{Name: "Museum Bahari", City: "Jakarta", Location: geo.Point{Lat: -6.1268, Lng: 106.8093}},
		{Name: "Glodok Chinatown", City: "Jakarta", Location: geo.Point{Lat: -6.1447, Lng: 106.8125}},
		{Name: "Petak Sembilan Market", City: "Jakarta", Location: geo.Point{Lat: -6.1452, Lng: 106.8115}},
		{Name: "Vihara Dharma Bhakti", City: "Jakarta", Location: geo.Point{Lat: -6.1440, Lng: 106.8130}},
		{Name: "Mangga Dua Square", City: "Jakarta", Location: geo.Point{Lat: -6.1385, Lng: 106.8265}},
		{Name: "WTC Mangga Dua", City: "Jakarta", Location: geo.Point{Lat: -6.1332, Lng: 106.8210}},
		{Name: "Dunia Fantasi", City: "Jakarta", Location: geo.Point{Lat: -6.1249, Lng: 106.8335}},
		{Name: "Sea World Ancol", City: "Jakarta", Location: geo.Point{Lat: -6.1249, Lng: 106.8427}},
		{Name: "Atlantis Water Adventure", City: "Jakarta", Location: geo.Point{Lat: -6.1240, Lng: 106.8390}},
		{Name: "Baywalk Mall Pluit", City: "Jakarta", Location: geo.Point{Lat: -6.1250, Lng: 106.7838}},
		{Name: "Emporium Pluit Mall", City: "Jakarta", Location: geo.Point{Lat: -6.1279, Lng: 106.7909}},
		{Name: "Pluit Village", City: "Jakarta", Location: geo.Point{Lat: -6.1158, Lng: 106.7898}},
		{Name: "PIK Avenue", City: "Jakarta", Location: geo.Point{Lat: -6.1093, Lng: 106.7411}},
		{Name: "Waterbom PIK", City: "Jakarta", Location: geo.Point{Lat: -6.1108, Lng: 106.7539}},
		{Name: "Mall Kelapa Gading", City: "Jakarta", Location: geo.Point{Lat: -6.1577, Lng: 106.9086}},
		{Name: "Mall of Indonesia", City: "Jakarta", Location: geo.Point{Lat: -6.1519, Lng: 106.8918}},
		{Name: "Mall Artha Gading", City: "Jakarta", Location: geo.Point{Lat: -6.1450, Lng: 106.8917}},
		{Name: "Jakarta Islamic Centre", City: "Jakarta", Location: geo.Point{Lat: -6.1131, Lng: 106.9183}},

		// West Jakarta — Grogol, Tanjung Duren, Kembangan.
		{Name: "Central Park Mall", City: "Jakarta", Location: geo.Point{Lat: -6.1776, Lng: 106.7903}},
		{Name: "Neo Soho Mall", City: "Jakarta", Location: geo.Point{Lat: -6.1751, Lng: 106.7900}},
		{Name: "Mall Taman Anggrek", City: "Jakarta", Location: geo.Point{Lat: -6.1786, Lng: 106.7925}},
		{Name: "Museum MACAN", City: "Jakarta", Location: geo.Point{Lat: -6.1917, Lng: 106.7742}},
		{Name: "Mall Ciputra", City: "Jakarta", Location: geo.Point{Lat: -6.1673, Lng: 106.7869}},
		{Name: "Universitas Trisakti", City: "Jakarta", Location: geo.Point{Lat: -6.1683, Lng: 106.7899}},
		{Name: "Roxy Square", City: "Jakarta", Location: geo.Point{Lat: -6.1664, Lng: 106.8032}},
		{Name: "Puri Indah Mall", City: "Jakarta", Location: geo.Point{Lat: -6.1876, Lng: 106.7386}},
		{Name: "Lippo Mall Puri", City: "Jakarta", Location: geo.Point{Lat: -6.1885, Lng: 106.7345}},
		{Name: "Binus University Kemanggisan", City: "Jakarta", Location: geo.Point{Lat: -6.2018, Lng: 106.7818}},

		// South Jakarta — Senayan, SCBD, Kuningan, Tebet, Blok M, Kemang, and beyond.
		{Name: "Jakarta Convention Center", City: "Jakarta", Location: geo.Point{Lat: -6.2133, Lng: 106.8064}},
		{Name: "Istora Senayan", City: "Jakarta", Location: geo.Point{Lat: -6.2211, Lng: 106.8033}},
		{Name: "Plaza Senayan", City: "Jakarta", Location: geo.Point{Lat: -6.2258, Lng: 106.7994}},
		{Name: "Senayan City", City: "Jakarta", Location: geo.Point{Lat: -6.2273, Lng: 106.7973}},
		{Name: "FX Sudirman", City: "Jakarta", Location: geo.Point{Lat: -6.2251, Lng: 106.8028}},
		{Name: "Pacific Place", City: "Jakarta", Location: geo.Point{Lat: -6.2242, Lng: 106.8098}},
		{Name: "ASHTA District 8", City: "Jakarta", Location: geo.Point{Lat: -6.2280, Lng: 106.8085}},
		{Name: "Universitas Atma Jaya", City: "Jakarta", Location: geo.Point{Lat: -6.2205, Lng: 106.8150}},
		{Name: "Lotte Shopping Avenue", City: "Jakarta", Location: geo.Point{Lat: -6.2242, Lng: 106.8228}},
		{Name: "Mall Ambassador", City: "Jakarta", Location: geo.Point{Lat: -6.2238, Lng: 106.8275}},
		{Name: "Kuningan City", City: "Jakarta", Location: geo.Point{Lat: -6.2288, Lng: 106.8290}},
		{Name: "Setiabudi One", City: "Jakarta", Location: geo.Point{Lat: -6.2079, Lng: 106.8302}},
		{Name: "Epicentrum Walk", City: "Jakarta", Location: geo.Point{Lat: -6.2178, Lng: 106.8360}},
		{Name: "Taman Rasuna", City: "Jakarta", Location: geo.Point{Lat: -6.2207, Lng: 106.8352}},
		{Name: "Balai Kartini", City: "Jakarta", Location: geo.Point{Lat: -6.2323, Lng: 106.8213}},
		{Name: "Museum Satria Mandala", City: "Jakarta", Location: geo.Point{Lat: -6.2400, Lng: 106.8140}},
		{Name: "Kota Kasablanka", City: "Jakarta", Location: geo.Point{Lat: -6.2237, Lng: 106.8425}},
		{Name: "Tebet Eco Park", City: "Jakarta", Location: geo.Point{Lat: -6.2362, Lng: 106.8483}},
		{Name: "Blok M Plaza", City: "Jakarta", Location: geo.Point{Lat: -6.2442, Lng: 106.7975}},
		{Name: "Pasaraya Blok M", City: "Jakarta", Location: geo.Point{Lat: -6.2437, Lng: 106.8005}},
		{Name: "Pasar Mayestik", City: "Jakarta", Location: geo.Point{Lat: -6.2437, Lng: 106.7887}},
		{Name: "Pasar Santa", City: "Jakarta", Location: geo.Point{Lat: -6.2436, Lng: 106.8146}},
		{Name: "Gandaria City", City: "Jakarta", Location: geo.Point{Lat: -6.2442, Lng: 106.7833}},
		{Name: "Pondok Indah Mall", City: "Jakarta", Location: geo.Point{Lat: -6.2657, Lng: 106.7833}},
		{Name: "Kemang Village", City: "Jakarta", Location: geo.Point{Lat: -6.2609, Lng: 106.8134}},
		{Name: "Cilandak Town Square", City: "Jakarta", Location: geo.Point{Lat: -6.2917, Lng: 106.7994}},
		{Name: "Ragunan Zoo", City: "Jakarta", Location: geo.Point{Lat: -6.3124, Lng: 106.8201}},
		{Name: "Pejaten Village", City: "Jakarta", Location: geo.Point{Lat: -6.2825, Lng: 106.8278}},
		{Name: "Setu Babakan", City: "Jakarta", Location: geo.Point{Lat: -6.3396, Lng: 106.8226}},

		// East Jakarta — Cililitan, Taman Mini.
		{Name: "Pusat Grosir Cililitan", City: "Jakarta", Location: geo.Point{Lat: -6.2637, Lng: 106.8659}},
		{Name: "Taman Mini Indonesia Indah", City: "Jakarta", Location: geo.Point{Lat: -6.3025, Lng: 106.8952}},
		{Name: "Tamini Square", City: "Jakarta", Location: geo.Point{Lat: -6.2914, Lng: 106.8818}},
	}
	for _, b := range sample {
		if _, err := svc.Create(b); err != nil {
			log.Printf("proximity: seed %q failed: %v", b.Name, err)
		}
	}
	fmt.Fprintf(os.Stderr, "proximity: seeded %d businesses\n", len(sample))
}
