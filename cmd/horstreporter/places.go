package main

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"horstreporter"
	"horstreporter/internal/maidenhead"

	"golang.org/x/text/unicode/norm"
)

// /api/places finds a city by name, so that an operator who does not know the
// locator of a place can enter it. The list is the embedded cities.tsv.

const (
	placesMaxResults = 8
	placesMinChars   = 2
	placesMaxChars   = 60
)

type placeResult struct {
	Name    string `json:"name"`
	Country string `json:"country"` // ISO 3166-1 alpha-2
	Locator string `json:"locator"` // 4 characters
}

type placeRow struct {
	placeResult
	// keys is "|own name|other spelling|...|", folded.
	keys string
}

// placeRows is the parsed list, largest population first.
var placeRows = sync.OnceValue(func() []placeRow { return parsePlaces(horstreporter.CitiesData) })

func parsePlaces(data string) []placeRow {
	rows := make([]placeRow, 0, strings.Count(data, "\n"))
	for line := range strings.Lines(data) {
		f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
		if len(f) != 5 {
			continue
		}
		lat, errLat := strconv.ParseFloat(f[2], 64)
		lng, errLng := strconv.ParseFloat(f[3], 64)
		if errLat != nil || errLng != nil {
			continue
		}
		keys := "|" + foldPlaceName(f[0]) + "|"
		if f[4] != "" {
			keys += f[4] + "|"
		}
		rows = append(rows, placeRow{placeResult{f[0], f[1], maidenhead.FromLatLng(lat, lng, 4)}, keys})
	}
	return rows
}

var placeLetters = strings.NewReplacer("ß", "ss", "æ", "ae", "œ", "oe", "ø", "o", "đ", "d", "ð", "d", "ł", "l", "þ", "th", "ı", "i")

var placeApostrophes = strings.NewReplacer("'", "", "’", "", "‘", "", "`", "", "´", "")

// foldPlaceName makes spellings comparable: lower case, no accents, one space
// between words. scripts/build-cities.mjs applies the same rules to the keys.
func foldPlaceName(s string) string {
	s = norm.NFD.String(strings.ToLower(s))
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.M, r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.FieldsFunc(placeLetters.Replace(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	}), " ")
}

const placeNoMatch = 5

// placeMatch says how well q matches the keys of a place, 0 is best.
func placeMatch(keys, q string) int {
	// Most places end here, which makes the search several times faster.
	if !strings.Contains(keys, q) {
		return placeNoMatch
	}
	start := "|" + q
	full := start + "|"
	switch {
	case strings.HasPrefix(keys, full):
		return 0
	case strings.Contains(keys, full):
		return 1
	case strings.HasPrefix(keys, start):
		return 2
	case strings.Contains(keys, start):
		return 3
	case strings.Contains(keys, " "+q):
		return 4
	}
	return placeNoMatch
}

// knownPlaceNames are common English and German names of large cities that are
// also the own name of a small place elsewhere. The large city comes first.
var knownPlaceNames = map[string][2]string{
	"breslau":  {"Wrocław", "PL"},
	"calcutta": {"Kolkata", "IN"},
	"canton":   {"Guangzhou", "CN"},
	"cologne":  {"Köln", "DE"},
	"madras":   {"Chennai", "IN"},
	"pekin":    {"Beijing", "CN"},
	"singapur": {"Singapore", "SG"},
}

var placeSaints = []string{"saint", "sainte", "sankt", "sint"}

// placeQueries returns the spellings to look for: "L'Aquila" is two words, but
// "Sana'a" is one, and "St. Ingbert" is "Sankt Ingbert".
func placeQueries(text string) []string {
	queries := []string{foldPlaceName(text)}
	if joined := foldPlaceName(placeApostrophes.Replace(text)); joined != queries[0] {
		queries = append(queries, joined)
	}
	words := strings.Fields(queries[0])
	for i, word := range words {
		with := func(other string) {
			w := slices.Clone(words)
			w[i] = other
			queries = append(queries, strings.Join(w, " "))
		}
		if word == "st" {
			for _, saint := range placeSaints {
				with(saint)
			}
			break
		}
		if slices.Contains(placeSaints, word) {
			with("st")
			break
		}
	}
	return queries
}

// splitPlaceCountry reads "Palma, ES", the form in which the client shows a
// place. The country can be incomplete while somebody types it.
func splitPlaceCountry(text string) (name, country string) {
	i := strings.LastIndexByte(text, ',')
	if i < 0 {
		return text, ""
	}
	country = strings.ToUpper(strings.TrimSpace(text[i+1:]))
	if len(country) > 2 {
		return text, ""
	}
	return text[:i], country
}

// hasPlaceAccents says if the text has letters outside ASCII. Only then is the
// exact spelling a sign of which place is meant.
func hasPlaceAccents(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool {
		return r > unicode.MaxASCII && (unicode.IsLetter(r) || unicode.Is(unicode.M, r))
	})
}

// searchPlaces returns the best matches. A full name comes before a beginning,
// the name of the city before its other spellings, and a match in a later word
// comes last. Inside each of these groups the larger city comes first. Two cases
// come before all groups: a name typed with its accents, and knownPlaceNames.
func searchPlaces(rows []placeRow, text string) []placeResult {
	name, country := splitPlaceCountry(text)
	name = norm.NFC.String(strings.TrimSpace(name))
	queries := placeQueries(name)
	if utf8.RuneCountInString(queries[0]) < placesMinChars {
		return []placeResult{}
	}
	accents := hasPlaceAccents(name)
	known := knownPlaceNames[queries[0]]
	var first []placeResult
	var groups [placeNoMatch][]placeResult
	for i := range rows {
		row := &rows[i]
		if !strings.HasPrefix(row.Country, country) {
			continue
		}
		g := placeNoMatch
		for _, q := range queries {
			g = min(g, placeMatch(row.keys, q))
		}
		if g == placeNoMatch {
			continue
		}
		if row.Name == known[0] && row.Country == known[1] || accents && strings.EqualFold(row.Name, name) {
			first = append(first, row.placeResult)
		} else if len(groups[g]) < placesMaxResults {
			groups[g] = append(groups[g], row.placeResult)
		}
	}
	out := make([]placeResult, 0, placesMaxResults)
	for _, g := range append([][]placeResult{first}, groups[:]...) {
		out = append(out, g[:min(len(g), placesMaxResults-len(out))]...)
	}
	return out
}

func placesHandler(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	places := []placeResult{}
	if utf8.RuneCountInString(q) <= placesMaxChars {
		places = searchPlaces(placeRows(), q)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_ = json.NewEncoder(w).Encode(map[string]any{"places": places})
}
