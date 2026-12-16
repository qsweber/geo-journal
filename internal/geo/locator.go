// Package geo finds which country, state or province, and US county a point is in, using
// Natural Earth's public-domain 1:10m boundaries, which package geodata embeds. It makes no
// network calls, so a lookup always gives the same answer for the same boundary data.
package geo

import (
	"fmt"
	"math"
	"time"

	"github.com/qsweber/geo-journal/internal/geo/boundaries"
)

// Version identifies what Locate produces. Bump it whenever its output changes (new boundary
// data, a new field, different rules), so stored locations with an older version can be
// found and recomputed: cmd/backfilllocations does that.
const Version = 1

// MaxDistanceKm is how far outside every region a point may be and still be placed in the
// nearest one. Boundaries are simplified and coastlines generalized, so a photo taken on a
// beach, a pier or a boat close to shore can fall just outside its region's shape.
const MaxDistanceKm = 10

type Status string

const (
	// StatusOK means the point is in, or within MaxDistanceKm of, a country.
	StatusOK Status = "ok"
	// StatusNoMatch means the point is far from every country, e.g. out at sea, or isn't a
	// valid coordinate.
	StatusNoMatch Status = "no_match"
)

// Location is what Locate finds for a point. It's stored on photo records, so it carries
// stable codes alongside names: ISO codes where they exist, which most map data can be joined
// on, and Natural Earth's own ids, which every region has.
type Location struct {
	Status Status `dynamodbav:"status"`
	// Continent is a two-letter continent code: AF, AN, AS, EU, NA, OC or SA. Each country is
	// on one continent (Russia is in Europe, Turkey in Asia). Empty for remote islands
	// Natural Earth puts on none.
	Continent string `dynamodbav:"continent,omitempty"`
	// Country is the ISO 3166-1 alpha-2 code, e.g. "US". Empty for the few places with none,
	// such as Northern Cyprus.
	Country     string `dynamodbav:"country,omitempty"`
	CountryName string `dynamodbav:"country_name,omitempty"`
	// NECountry is Natural Earth's ADM0_A3 code for the country, e.g. "USA".
	NECountry string `dynamodbav:"ne_country,omitempty"`
	// Subdivision is the ISO 3166-2 code of the state or province, e.g. "US-OR". Empty when
	// Natural Earth has no ISO code for it.
	Subdivision     string `dynamodbav:"subdivision,omitempty"`
	SubdivisionName string `dynamodbav:"subdivision_name,omitempty"`
	// NESubdivision is Natural Earth's adm1_code for the state or province, e.g. "USA-3521".
	NESubdivision string `dynamodbav:"ne_subdivision,omitempty"`
	// County is the 5-digit FIPS code of the US county (or Puerto Rico municipio), e.g. "41051".
	County     string `dynamodbav:"county,omitempty"`
	CountyName string `dynamodbav:"county_name,omitempty"`
	// DistanceKm is how far the point is outside the region it was placed in; 0 if inside.
	DistanceKm float64 `dynamodbav:"distance_km,omitempty"`
	// Source names the boundary data, e.g. "naturalearth-v5.1.2".
	Source string `dynamodbav:"source"`
	// Version is the Version of the code that produced the location.
	Version int `dynamodbav:"version"`
	// GeocodedAt is when the location was computed, in Unix seconds.
	GeocodedAt int64 `dynamodbav:"geocoded_at"`
}

type shape struct {
	bbox  [4]int32
	rings [][]int32
}

// Locator looks points up in the boundary data. It is safe for concurrent use.
type Locator struct {
	ds            *boundaries.Dataset
	countries     []shape
	subdivisions  []shape
	counties      []shape
	allCountries  []int // countries that have shapes of their own
	allSubs       []int
	countiesBySub map[int][]int
	now           func() time.Time
}

// NewLocator decodes boundary data, normally geodata.Boundaries, which takes a fraction of a
// second.
func NewLocator(data []byte) (*Locator, error) {
	ds, err := boundaries.Read(data)
	if err != nil {
		return nil, err
	}
	l := &Locator{ds: ds, countiesBySub: map[int][]int{}, now: time.Now}
	if l.countries, err = decodeShapes(ds.Countries); err != nil {
		return nil, err
	}
	if l.subdivisions, err = decodeShapes(ds.Subdivisions); err != nil {
		return nil, err
	}
	if l.counties, err = decodeShapes(ds.Counties); err != nil {
		return nil, err
	}
	for i, s := range l.countries {
		if len(s.rings) > 0 {
			l.allCountries = append(l.allCountries, i)
		}
	}
	for i := range l.subdivisions {
		l.allSubs = append(l.allSubs, i)
	}
	for i, county := range ds.Counties {
		l.countiesBySub[county.Parent] = append(l.countiesBySub[county.Parent], i)
	}
	return l, nil
}

func decodeShapes(regions []boundaries.Region) ([]shape, error) {
	shapes := make([]shape, len(regions))
	for i, r := range regions {
		shapes[i].bbox = r.BBox
		for _, encoded := range r.Rings {
			ring, err := boundaries.DecodeRing(encoded)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", r.NEID, err)
			}
			shapes[i].rings = append(shapes[i].rings, ring)
		}
	}
	return shapes, nil
}

// Locate finds the country, state or province, and US county the point is in.
func (l *Locator) Locate(lat, lng float64) Location {
	loc := Location{
		Status:     StatusNoMatch,
		Source:     l.ds.Source,
		Version:    Version,
		GeocodedAt: l.now().Unix(),
	}
	if math.IsNaN(lat) || math.IsNaN(lng) || lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return loc
	}
	p := point{x: boundaries.ToFixed(lng), y: boundaries.ToFixed(lat), lat: lat}

	country := -1
	sub, distance := find(l.subdivisions, l.allSubs, p)
	if sub >= 0 {
		country = l.ds.Subdivisions[sub].Parent
	} else {
		// Only the few countries with no states or provinces have shapes of their own.
		country, distance = find(l.countries, l.allCountries, p)
	}
	if country < 0 {
		return loc
	}

	c := l.ds.Countries[country]
	loc.Status = StatusOK
	loc.Continent, loc.Country, loc.CountryName, loc.NECountry = c.Continent, c.Code, c.Name, c.NEID
	loc.DistanceKm = math.Round(distance*10) / 10
	if sub < 0 {
		return loc
	}

	s := l.ds.Subdivisions[sub]
	loc.Subdivision, loc.SubdivisionName, loc.NESubdivision = s.Code, s.Name, s.NEID
	// Only counties of the state already found, so simplified county lines that stray over a
	// state line can't put the point in a county of a different state.
	if county, _ := find(l.counties, l.countiesBySub[sub], p); county >= 0 {
		loc.County, loc.CountyName = l.ds.Counties[county].Code, l.ds.Counties[county].Name
	}
	return loc
}

type point struct {
	x, y int32
	lat  float64
}

const kmPerDegree = 111.32

// find returns the candidate shape containing p, or else the nearest one within
// MaxDistanceKm and its distance in km, or else -1.
func find(shapes []shape, candidates []int, p point) (int, float64) {
	for _, i := range candidates {
		s := shapes[i]
		if p.x >= s.bbox[0] && p.x <= s.bbox[2] && p.y >= s.bbox[1] && p.y <= s.bbox[3] && contains(s.rings, p) {
			return i, 0
		}
	}

	// Kilometres per fixed-point unit, east-west and north-south, near the point.
	kmY := kmPerDegree / boundaries.CoordScale
	kmX := kmY * math.Max(math.Cos(p.lat*math.Pi/180), 0.01)
	marginX, marginY := int32(MaxDistanceKm/kmX)+1, int32(MaxDistanceKm/kmY)+1

	best, bestDistance := -1, math.Inf(1)
	for _, i := range candidates {
		s := shapes[i]
		if p.x < s.bbox[0]-marginX || p.x > s.bbox[2]+marginX || p.y < s.bbox[1]-marginY || p.y > s.bbox[3]+marginY {
			continue
		}
		if d := distanceKm(s.rings, p, kmX, kmY); d < bestDistance {
			best, bestDistance = i, d
		}
	}
	if bestDistance > MaxDistanceKm {
		return -1, 0
	}
	return best, bestDistance
}

// contains reports whether p is inside the rings, by the even-odd rule: inside an outer ring
// and not in one of its holes.
func contains(rings [][]int32, p point) bool {
	inside := false
	x, y := float64(p.x), float64(p.y)
	for _, ring := range rings {
		n := len(ring) / 2
		for i, j := 0, n-1; i < n; j, i = i, i+1 {
			xi, yi := float64(ring[2*i]), float64(ring[2*i+1])
			xj, yj := float64(ring[2*j]), float64(ring[2*j+1])
			if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
				inside = !inside
			}
		}
	}
	return inside
}

// distanceKm is the distance from p to the nearest edge of the rings, measured on a flat
// projection around p, which is accurate enough over MaxDistanceKm.
func distanceKm(rings [][]int32, p point, kmX, kmY float64) float64 {
	nearest := math.Inf(1)
	for _, ring := range rings {
		n := len(ring) / 2
		for i, j := 0, n-1; i < n; j, i = i, i+1 {
			a := [2]float64{float64(ring[2*j]-p.x) * kmX, float64(ring[2*j+1]-p.y) * kmY}
			b := [2]float64{float64(ring[2*i]-p.x) * kmX, float64(ring[2*i+1]-p.y) * kmY}
			nearest = math.Min(nearest, originDistance(a, b))
		}
	}
	return nearest
}

// originDistance is the distance from the origin to the segment a-b.
func originDistance(a, b [2]float64) float64 {
	dx, dy := b[0]-a[0], b[1]-a[1]
	t := 0.0
	if lengthSq := dx*dx + dy*dy; lengthSq > 0 {
		t = math.Max(0, math.Min(1, -(a[0]*dx+a[1]*dy)/lengthSq))
	}
	return math.Hypot(a[0]+t*dx, a[1]+t*dy)
}
