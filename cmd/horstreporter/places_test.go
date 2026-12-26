package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"horstreporter"
)

func getPlaces(t *testing.T, q string) []placeResult {
	t.Helper()
	rec := httptest.NewRecorder()
	placesHandler(rec, httptest.NewRequest("GET", "/api/places?q="+url.QueryEscape(q), nil))
	var got struct{ Places []placeResult }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
		t.Fatalf("%q: status %d, body %s", q, rec.Code, rec.Body)
	}
	if got.Places == nil {
		t.Fatalf("%q: places must be a list, got %s", q, rec.Body)
	}
	return got.Places
}

func TestPlacesFindsCities(t *testing.T) {
	for q, want := range map[string]placeResult{
		"Lengerich":         {"Lengerich", "DE", "JO32"},
		"palma":             {"Palma", "ES", "JM19"},
		"Palma de Mallorca": {"Palma", "ES", "JM19"},
		"arta":              {"Artà", "ES", "JM19"},
		"  ARTÀ ":           {"Artà", "ES", "JM19"},
		"Köln":              {"Köln", "DE", "JO30"},
		"koln":              {"Köln", "DE", "JO30"},
		"Koeln":             {"Köln", "DE", "JO30"},
		"cologne":           {"Köln", "DE", "JO30"},
		"sana'a":            {"Sanaa", "YE", "LK25"},
		"l’aquila":          {"L'Aquila", "IT", "JN62"},
		"tromsø":            {"Tromsø", "NO", "JP99"},
		"tromso":            {"Tromsø", "NO", "JP99"},
		"saint-tropez":      {"Saint-Tropez", "FR", "JN33"},
		"aquila":            {"L'Aquila", "IT", "JN62"},
		"new york":          {"New York City", "US", "FN20"},
	} {
		found := false
		for _, p := range getPlaces(t, q) {
			found = found || p == want
		}
		if !found {
			t.Errorf("%q: %v is not in %v", q, want, getPlaces(t, q))
		}
	}
	if got := getPlaces(t, "artà"); got[0].Country != "ES" {
		t.Errorf("the name with the same accents must come first: %v", got)
	}
	if got := getPlaces(t, "palma"); got[0].Country != "ES" {
		t.Errorf("the larger Palma must come first: %v", got)
	}
}

func TestPlacesFirstResult(t *testing.T) {
	for q, want := range map[string]string{
		// The larger city wins if the text has no accents.
		"bogota": "Bogotá CO FJ24", "medellin": "Medellín CO FJ26", "leon": "León NI",
		"artà": "Artà ES JM19", "arta\u0300": "Artà ES JM19",
		// Common names that a small place elsewhere has too.
		"cologne": "Köln DE", "singapur": "Singapore SG", "calcutta": "Kolkata IN", "breslau": "Wrocław PL",
		"canton": "Guangzhou CN", "pekin": "Beijing CN", "madras": "Chennai IN",
		"dili": "Dili TL", "porto": "Porto PT",
		"munich": "Munich DE", "münchen": "Munich DE", "wien": "Vienna AT", "mailand": "Milan IT", "moskau": "Moscow RU", "londres": "London GB",
		"st. ingbert": "Sankt Ingbert DE", "St Nazaire": "Saint-Nazaire FR", "st germain-en-laye": "Saint-Germain-en-Laye FR",
		"Saint Catharines": "St. Catharines CA", "st. petersburg": "Saint Petersburg RU",
		// Close to the border of a grid square.
		"valencia, ve": "Valencia VE FK50", "gold coast": "Gold Coast AU QG61",
		"Palma, ES": "Palma ES JM19", "Palma, B": "Palma BR", "palma,": "Palma ES", "Victoria, SC": "Victoria SC LI75",
		"subang jaya": "Subang Jaya MY",
	} {
		got := getPlaces(t, q)
		if len(got) == 0 || !strings.HasPrefix(got[0].Name+" "+got[0].Country+" "+got[0].Locator, want) {
			t.Errorf("%q: want %s first, got %v", q, want, got)
		}
	}
	if got := getPlaces(t, "Portland, Maine"); len(got) != 0 {
		t.Errorf("an unknown addition must not be ignored: %v", got)
	}
}

func TestPlacesLimits(t *testing.T) {
	for _, q := range []string{"", "a", " a ", "..", strings.Repeat("a", 61), "zzqqxx", "|"} {
		if got := getPlaces(t, q); len(got) != 0 {
			t.Errorf("%q: want no place, got %v", q, got)
		}
	}
	if got := getPlaces(t, "sa"); len(got) != placesMaxResults {
		t.Errorf("want %d places, got %d", placesMaxResults, len(got))
	}
}

func TestSearchPlacesOrder(t *testing.T) {
	rows := parsePlaces("Alpha Bonn\tXX\t0\t0\t\n" + // later word
		"Gamma\tXX\t0\t0\tbonnville\n" + // other spelling, beginning
		"Bonnland\tXX\t0\t0\t\n" + // name, beginning
		"Delta\tXX\t0\t0\tbonn\n" + // other spelling, full
		"Bonn\tXX\t0\t0\t\n" + // full name
		"Bonn\tYY\t0\t0\t\n" +
		"Carbonn\tXX\t0\t0\t\n" + // inside a word: no match
		"broken line\n")
	var got []string
	for _, p := range searchPlaces(rows, "bonn") {
		got = append(got, p.Name+p.Country)
	}
	if s := strings.Join(got, ","); s != "BonnXX,BonnYY,DeltaXX,BonnlandXX,GammaXX,Alpha BonnXX" {
		t.Fatalf("order = %s", s)
	}
}

func TestCityListIsComplete(t *testing.T) {
	rows := placeRows()
	if n := strings.Count(strings.TrimSuffix(horstreporter.CitiesData, "\n"), "\n") + 1; len(rows) != n || n < 60000 {
		t.Fatalf("%d rows parsed of %d", len(rows), n)
	}
	for _, r := range rows {
		if len(r.Locator) != 4 || len(r.Country) != 2 || r.keys == "||" {
			t.Fatalf("bad row %+v", r)
		}
	}
}

func BenchmarkSearchPlaces(b *testing.B) {
	rows := placeRows()
	b.ResetTimer()
	for b.Loop() {
		searchPlaces(rows, "sa")
	}
}
