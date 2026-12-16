package boundaries

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"
)

// BuildInput is the Natural Earth data a boundary file is built from: the GeoJSON of
// ne_10m_admin_0_countries, ne_10m_admin_1_states_provinces and ne_10m_admin_2_counties.
type BuildInput struct {
	Source       string
	Countries    io.Reader
	Subdivisions io.Reader
	Counties     io.Reader
	// Tolerance is how far, in degrees, simplification may move a boundary.
	Tolerance float64
}

// BuildStats describes a built file, for the generator to report.
type BuildStats struct {
	Countries, Subdivisions, Counties int
	PointsIn, PointsOut               int
	// SkippedCounties are the FIPS codes of counties left out because their state or
	// territory has no ISO code to link them by.
	SkippedCounties []string
}

// Build reads Natural Earth GeoJSON and writes the compact boundary file the geo package embeds.
func Build(in BuildInput, w io.Writer) (BuildStats, error) {
	var stats BuildStats
	ds := &Dataset{Source: in.Source}

	countryFeatures, err := readFeatures(in.Countries)
	if err != nil {
		return stats, fmt.Errorf("countries: %w", err)
	}
	subdivisionFeatures, err := readFeatures(in.Subdivisions)
	if err != nil {
		return stats, fmt.Errorf("states and provinces: %w", err)
	}
	countyFeatures, err := readFeatures(in.Counties)
	if err != nil {
		return stats, fmt.Errorf("counties: %w", err)
	}

	// A country's own shape is only needed if no state or province covers it.
	hasSubdivisions := map[string]bool{}
	for _, f := range subdivisionFeatures {
		hasSubdivisions[f.prop("adm0_a3")] = true
	}

	countryIndex := map[string]int{}
	for _, f := range countryFeatures {
		neID := f.prop("ADM0_A3")
		continent, ok := continentCodes[f.prop("CONTINENT")]
		if !ok {
			return stats, fmt.Errorf("country %s: unknown continent %q", neID, f.prop("CONTINENT"))
		}
		r := Region{
			Code:      isoCountryCode(f.prop("ISO_A2_EH")),
			NEID:      neID,
			Name:      f.prop("NAME"),
			Continent: continent,
			Parent:    -1,
		}
		if !hasSubdivisions[neID] {
			if err := setShape(&r, f, in.Tolerance, &stats); err != nil {
				return stats, fmt.Errorf("country %s: %w", neID, err)
			}
		}
		countryIndex[neID] = len(ds.Countries)
		ds.Countries = append(ds.Countries, r)
	}

	subdivisionIndex := map[string]int{}
	for _, f := range subdivisionFeatures {
		neID := f.prop("adm1_code")
		parent, ok := countryIndex[f.prop("adm0_a3")]
		if !ok {
			return stats, fmt.Errorf("state or province %s: unknown country %q", neID, f.prop("adm0_a3"))
		}
		r := Region{
			Code:   isoSubdivisionCode(f.prop("iso_3166_2")),
			NEID:   neID,
			Name:   f.prop("name"),
			Parent: parent,
		}
		if err := setShape(&r, f, in.Tolerance, &stats); err != nil {
			return stats, fmt.Errorf("state or province %s: %w", neID, err)
		}
		if r.Code != "" {
			subdivisionIndex[r.Code] = len(ds.Subdivisions)
		}
		ds.Subdivisions = append(ds.Subdivisions, r)
	}

	for _, f := range countyFeatures {
		code := strings.TrimPrefix(f.prop("FIPS"), "US")
		if f.prop("ISO_A2") != "US" || len(code) != 5 {
			return stats, fmt.Errorf("county %q: not a US county with a FIPS code", f.prop("FIPS"))
		}
		parent, ok := subdivisionIndex["US-"+f.prop("REGION")]
		if !ok {
			// The US Virgin Islands' three counties: Natural Earth gives the islands no ISO
			// codes, so they can't be linked, and each is a whole island, which its
			// subdivision already covers.
			stats.SkippedCounties = append(stats.SkippedCounties, code)
			continue
		}
		r := Region{Code: code, NEID: f.prop("FIPS"), Name: f.prop("NAME"), Parent: parent}
		if err := setShape(&r, f, in.Tolerance, &stats); err != nil {
			return stats, fmt.Errorf("county %s: %w", code, err)
		}
		ds.Counties = append(ds.Counties, r)
	}

	stats.Countries, stats.Subdivisions, stats.Counties = len(ds.Countries), len(ds.Subdivisions), len(ds.Counties)
	return stats, Write(w, ds)
}

// continentCodes maps Natural Earth's CONTINENT names to the usual two-letter codes. Natural
// Earth puts each country on one continent (Russia in Europe, Turkey in Asia), and remote
// islands such as the British Indian Ocean Territory on none.
var continentCodes = map[string]string{
	"Africa":                  "AF",
	"Antarctica":              "AN",
	"Asia":                    "AS",
	"Europe":                  "EU",
	"North America":           "NA",
	"Oceania":                 "OC",
	"South America":           "SA",
	"Seven seas (open ocean)": "",
}

var (
	isoCountryPattern     = regexp.MustCompile(`^[A-Z]{2}$`)
	isoSubdivisionPattern = regexp.MustCompile(`^[A-Z]{2}-[A-Z0-9]{1,3}$`)
)

// isoCountryCode returns Natural Earth's ISO_A2_EH value, or "" for the few places with no ISO
// code, which Natural Earth marks -99 (such as Northern Cyprus and Somaliland).
func isoCountryCode(value string) string {
	if isoCountryPattern.MatchString(value) {
		return value
	}
	return ""
}

// isoSubdivisionCode returns Natural Earth's iso_3166_2 value, or "" for its placeholders,
// which look like XK-X02~ or -99-X16~.
func isoSubdivisionCode(value string) string {
	if isoSubdivisionPattern.MatchString(value) {
		return value
	}
	return ""
}

type feature struct {
	Properties map[string]any `json:"properties"`
	Geometry   struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	} `json:"geometry"`
}

func (f feature) prop(name string) string {
	switch v := f.Properties[name].(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func readFeatures(r io.Reader) ([]feature, error) {
	var collection struct {
		Features []feature `json:"features"`
	}
	if err := json.NewDecoder(r).Decode(&collection); err != nil {
		return nil, err
	}
	return collection.Features, nil
}

// rings returns the feature's polygon rings, outer rings and holes alike.
func (f feature) rings() ([][][2]float64, error) {
	switch f.Geometry.Type {
	case "Polygon":
		var rings [][][2]float64
		err := json.Unmarshal(f.Geometry.Coordinates, &rings)
		return rings, err
	case "MultiPolygon":
		var polygons [][][][2]float64
		if err := json.Unmarshal(f.Geometry.Coordinates, &polygons); err != nil {
			return nil, err
		}
		var rings [][][2]float64
		for _, polygon := range polygons {
			rings = append(rings, polygon...)
		}
		return rings, nil
	default:
		return nil, fmt.Errorf("unsupported geometry type %q", f.Geometry.Type)
	}
}

func setShape(r *Region, f feature, tolerance float64, stats *BuildStats) error {
	rings, err := f.rings()
	if err != nil {
		return err
	}
	r.BBox = [4]int32{math.MaxInt32, math.MaxInt32, math.MinInt32, math.MinInt32}
	for _, ring := range rings {
		// GeoJSON repeats a ring's first point at its end; the stored ring is implicitly closed.
		if len(ring) > 1 && ring[0] == ring[len(ring)-1] {
			ring = ring[:len(ring)-1]
		}
		if len(ring) < 3 {
			continue
		}
		stats.PointsIn += len(ring)

		simplified := simplifyRing(ring, tolerance)
		points := make([]int32, 0, len(simplified)*2)
		for _, p := range simplified {
			x, y := ToFixed(p[0]), ToFixed(p[1])
			points = append(points, x, y)
			r.BBox[0], r.BBox[1] = min(r.BBox[0], x), min(r.BBox[1], y)
			r.BBox[2], r.BBox[3] = max(r.BBox[2], x), max(r.BBox[3], y)
		}
		stats.PointsOut += len(simplified)
		r.Rings = append(r.Rings, EncodeRing(points))
	}
	if len(r.Rings) == 0 {
		return fmt.Errorf("no polygon rings")
	}
	return nil
}

// simplifyRing simplifies a ring with the Douglas-Peucker algorithm. A ring that would
// collapse below a triangle, such as a tiny island, is kept as it is, so it isn't lost.
func simplifyRing(ring [][2]float64, tolerance float64) [][2]float64 {
	if tolerance <= 0 || len(ring) <= 4 {
		return ring
	}
	// Treat the ring as a line from its first point, around, and back to it, so the closing
	// edge is simplified too.
	line := append(ring[:len(ring):len(ring)], ring[0])
	keep := make([]bool, len(line))
	keep[0], keep[len(line)-1] = true, true

	type span struct{ from, to int }
	stack := []span{{0, len(line) - 1}}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		farthest, farthestDist := -1, tolerance
		for i := s.from + 1; i < s.to; i++ {
			if d := segmentDistance(line[i], line[s.from], line[s.to]); d > farthestDist {
				farthest, farthestDist = i, d
			}
		}
		if farthest >= 0 {
			keep[farthest] = true
			stack = append(stack, span{s.from, farthest}, span{farthest, s.to})
		}
	}

	var out [][2]float64
	for i := 0; i < len(line)-1; i++ {
		if keep[i] {
			out = append(out, line[i])
		}
	}
	if len(out) < 3 {
		return ring
	}
	return out
}

// segmentDistance is the planar distance from p to the segment a-b, in the units of the
// coordinates.
func segmentDistance(p, a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	t := 0.0
	if lengthSq := dx*dx + dy*dy; lengthSq > 0 {
		t = math.Max(0, math.Min(1, ((p[0]-a[0])*dx+(p[1]-a[1])*dy)/lengthSq))
	}
	return math.Hypot(p[0]-(a[0]+t*dx), p[1]-(a[1]+t*dy))
}
