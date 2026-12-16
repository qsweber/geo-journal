package geo

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/qsweber/geo-journal/internal/geo/geodata"
)

var (
	locatorOnce sync.Once
	testLocator *Locator
	locatorErr  error
)

// locator decodes the embedded boundary data once for all the tests.
func locator(t *testing.T) *Locator {
	t.Helper()
	locatorOnce.Do(func() {
		testLocator, locatorErr = NewLocator(geodata.Boundaries)
	})
	if locatorErr != nil {
		t.Fatalf("NewLocator: %v", locatorErr)
	}
	return testLocator
}

func TestLocate(t *testing.T) {
	tests := []struct {
		name     string
		lat, lng float64
		want     Location
	}{
		{"a US city", 45.5231, -122.6765, Location{
			Continent: "NA", Country: "US", CountryName: "United States of America", NECountry: "USA",
			Subdivision: "US-OR", SubdivisionName: "Oregon", NESubdivision: "USA-3525",
			County: "41051", CountyName: "Multnomah",
		}},
		{"DC", 38.8977, -77.0365, Location{
			Continent: "NA", Country: "US", CountryName: "United States of America", NECountry: "USA",
			Subdivision: "US-DC", SubdivisionName: "District of Columbia", NESubdivision: "USA-3556",
			County: "11001", CountyName: "Washington DC",
		}},
		{"Puerto Rico, a territory with municipios", 18.4655, -66.1057, Location{
			Continent: "NA", Country: "PR", CountryName: "Puerto Rico", NECountry: "PRI",
			Subdivision: "US-PR", SubdivisionName: "Puerto Rico", NESubdivision: "PRI-5260",
			County: "72127", CountyName: "San Juan",
		}},
		{"a European capital", 48.8566, 2.3522, Location{
			Continent: "EU", Country: "FR", CountryName: "France", NECountry: "FRA",
			Subdivision: "FR-75", SubdivisionName: "Paris", NESubdivision: "FRA-5333",
		}},
		{"a microstate", 41.9029, 12.4534, Location{
			Continent: "EU", Country: "VA", CountryName: "Vatican", NECountry: "VAT",
			SubdivisionName: "Vatican", NESubdivision: "VAT+00?",
		}},
		{"a place with no ISO country code", 35.19, 33.36, Location{
			Continent: "AS", CountryName: "N. Cyprus", NECountry: "CYN",
			SubdivisionName: "Northern Cyprus", NESubdivision: "CYN+00?",
		}},
		{"just offshore, placed in the nearest county", 37.8267, -122.4230, Location{
			Continent: "NA", Country: "US", CountryName: "United States of America", NECountry: "USA",
			Subdivision: "US-CA", SubdivisionName: "California", NESubdivision: "USA-3521",
			County: "06075", CountyName: "San Francisco", DistanceKm: 1.8,
		}},
		{"east of the antimeridian", -16.7, -179.9, Location{
			Continent: "OC", Country: "FJ", CountryName: "Fiji", NECountry: "FJI",
			Subdivision: "FJ-N", SubdivisionName: "Northern", NESubdivision: "FJI-2619",
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := locator(t).Locate(tt.lat, tt.lng)
			tt.want.Status = StatusOK
			tt.want.Source, tt.want.Version, tt.want.GeocodedAt = got.Source, got.Version, got.GeocodedAt
			if got != tt.want {
				t.Errorf("Locate(%v, %v) =\n  %+v\nwant\n  %+v", tt.lat, tt.lng, got, tt.want)
			}
		})
	}
}

func TestLocate_NoMatch(t *testing.T) {
	for _, p := range [][2]float64{
		{0, 0},    // "null island", in the Gulf of Guinea
		{30, -40}, // the middle of the Atlantic
		{91, 0},   // not a coordinate
		{0, 181},  // not a coordinate
		{math.NaN(), 0},
	} {
		got := locator(t).Locate(p[0], p[1])
		if got.Status != StatusNoMatch || got.Country != "" || got.CountryName != "" {
			t.Errorf("Locate(%v, %v) = %+v, want no match", p[0], p[1], got)
		}
	}
}

func TestLocate_Metadata(t *testing.T) {
	l, err := NewLocator(geodata.Boundaries)
	if err != nil {
		t.Fatal(err)
	}
	l.now = func() time.Time { return time.Unix(1700000000, 0) }

	got := l.Locate(0, 0)
	if got.Source != "naturalearth-v5.1.2" || got.Version != Version || got.GeocodedAt != 1700000000 {
		t.Errorf("Source, Version, GeocodedAt = %q, %d, %d", got.Source, got.Version, got.GeocodedAt)
	}
}

func TestNewLocator_RejectsCorruptData(t *testing.T) {
	if _, err := NewLocator([]byte("not gzip")); err == nil {
		t.Error("NewLocator accepted corrupt data")
	}
}

func BenchmarkLocate(b *testing.B) {
	l, err := NewLocator(geodata.Boundaries)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < b.N; i++ {
		l.Locate(45.5231, -122.6765)
	}
}
