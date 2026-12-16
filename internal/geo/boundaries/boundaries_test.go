package boundaries

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestRingRoundTrip(t *testing.T) {
	points := []int32{-1226765, 455231, -1226000, 455300, 1799999, -900000, 0, 0}
	got, err := DecodeRing(EncodeRing(points))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, points) {
		t.Errorf("round trip = %v, want %v", got, points)
	}
	if _, err := DecodeRing([]byte{0x80}); err == nil {
		t.Error("DecodeRing accepted a truncated ring")
	}
}

func TestSimplifyRing(t *testing.T) {
	// A square with a point that sticks out 0.001 from its bottom edge, and one that doesn't.
	ring := [][2]float64{{0, 0}, {0.5, -0.001}, {1, 0}, {1, 1}, {0.5, 1.00001}, {0, 1}}

	got := simplifyRing(ring, 0.0005)
	want := [][2]float64{{0, 0}, {0.5, -0.001}, {1, 0}, {1, 1}, {0, 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("simplifyRing = %v, want %v", got, want)
	}

	// A sliver that would collapse below a triangle is kept whole.
	sliver := [][2]float64{{0, 0}, {1, 0.0001}, {2, 0}, {1, -0.0001}, {0.5, 0}}
	if got := simplifyRing(sliver, 0.01); !reflect.DeepEqual(got, sliver) {
		t.Errorf("simplifyRing(sliver) = %v, want it unchanged", got)
	}
}

func TestISOCodes(t *testing.T) {
	for value, want := range map[string]string{"US": "US", "-99": "", "": ""} {
		if got := isoCountryCode(value); got != want {
			t.Errorf("isoCountryCode(%q) = %q, want %q", value, got, want)
		}
	}
	for value, want := range map[string]string{
		"US-OR": "US-OR", "FR-75": "FR-75", "RU-MOS": "RU-MOS",
		"XK-X02~": "", "-99-X16~": "", "": "",
	} {
		if got := isoSubdivisionCode(value); got != want {
			t.Errorf("isoSubdivisionCode(%q) = %q, want %q", value, got, want)
		}
	}
}

const testCountries = `{"features": [
  {"properties": {"ADM0_A3": "USA", "ISO_A2_EH": "US", "NAME": "United States", "CONTINENT": "North America"},
   "geometry": {"type": "Polygon", "coordinates": [[[0,0],[10,0],[10,10],[0,10],[0,0]]]}},
  {"properties": {"ADM0_A3": "BRT", "ISO_A2_EH": "-99", "NAME": "Bir Tawil", "CONTINENT": "Africa"},
   "geometry": {"type": "MultiPolygon", "coordinates": [[[[20,0],[21,0],[21,1],[20,0]]]]}}
]}`

const testSubdivisions = `{"features": [
  {"properties": {"adm1_code": "USA-1", "adm0_a3": "USA", "iso_3166_2": "US-OR", "name": "Oregon"},
   "geometry": {"type": "Polygon", "coordinates": [[[0,0],[10,0],[10,10],[0,10],[0,0]]]}}
]}`

const testCounties = `{"features": [
  {"properties": {"FIPS": "US41051", "ISO_A2": "US", "REGION": "OR", "NAME": "Multnomah"},
   "geometry": {"type": "Polygon", "coordinates": [[[0,0],[5,0],[5,5],[0,5],[0,0]]]}},
  {"properties": {"FIPS": "US78010", "ISO_A2": "US", "REGION": "VI", "NAME": "St. Croix"},
   "geometry": {"type": "Polygon", "coordinates": [[[0,0],[1,0],[1,1],[0,0]]]}}
]}`

func TestBuild(t *testing.T) {
	var out bytes.Buffer
	stats, err := Build(BuildInput{
		Source:       "test",
		Countries:    strings.NewReader(testCountries),
		Subdivisions: strings.NewReader(testSubdivisions),
		Counties:     strings.NewReader(testCounties),
		Tolerance:    0.0005,
	}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stats.SkippedCounties, []string{"78010"}) {
		t.Errorf("SkippedCounties = %v, want [78010]", stats.SkippedCounties)
	}

	ds, err := Read(out.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if ds.Source != "test" || len(ds.Countries) != 2 || len(ds.Subdivisions) != 1 || len(ds.Counties) != 1 {
		t.Fatalf("dataset = %+v", ds)
	}

	us, birTawil := ds.Countries[0], ds.Countries[1]
	if us.Code != "US" || us.Continent != "NA" || len(us.Rings) != 0 {
		t.Errorf("US = %+v; want code US, continent NA, and no shape of its own", us)
	}
	if birTawil.Code != "" || birTawil.Continent != "AF" || len(birTawil.Rings) != 1 {
		t.Errorf("Bir Tawil = %+v; want no code, continent AF, and its own shape", birTawil)
	}
	if s := ds.Subdivisions[0]; s.Code != "US-OR" || s.Parent != 0 || s.BBox != [4]int32{0, 0, 100000, 100000} {
		t.Errorf("subdivision = %+v", s)
	}
	if c := ds.Counties[0]; c.Code != "41051" || c.NEID != "US41051" || c.Parent != 0 {
		t.Errorf("county = %+v", c)
	}
}

func TestBuild_RejectsUnknownContinent(t *testing.T) {
	countries := strings.Replace(testCountries, `"Africa"`, `"Atlantis"`, 1)
	_, err := Build(BuildInput{
		Countries:    strings.NewReader(countries),
		Subdivisions: strings.NewReader(testSubdivisions),
		Counties:     strings.NewReader(testCounties),
	}, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "Atlantis") {
		t.Errorf("err = %v, want an unknown continent error", err)
	}
}
