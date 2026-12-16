// Command geodata builds internal/geo/geodata/boundaries.gob.gz, the boundary data the photo geocoder
// embeds, from Natural Earth's GeoJSON. Run it through `make geodata`, which downloads the
// pinned Natural Earth release first.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/qsweber/geo-journal/internal/geo/boundaries"
)

func main() {
	in := flag.String("in", "", "directory holding the Natural Earth GeoJSON files")
	out := flag.String("out", "internal/geo/geodata/boundaries.gob.gz", "file to write")
	source := flag.String("source", "", `name of the data, e.g. "naturalearth-v5.1.2"`)
	tolerance := flag.Float64("tolerance", 0.0005, "how far simplification may move a boundary, in degrees")
	flag.Parse()
	if *in == "" || *source == "" {
		flag.Usage()
		os.Exit(2)
	}

	open := func(name string) *os.File {
		f, err := os.Open(filepath.Join(*in, name))
		if err != nil {
			log.Fatal(err)
		}
		return f
	}
	countries := open("ne_10m_admin_0_countries.geojson")
	defer countries.Close()
	subdivisions := open("ne_10m_admin_1_states_provinces.geojson")
	defer subdivisions.Close()
	counties := open("ne_10m_admin_2_counties.geojson")
	defer counties.Close()

	f, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	stats, err := boundaries.Build(boundaries.BuildInput{
		Source:       *source,
		Countries:    countries,
		Subdivisions: subdivisions,
		Counties:     counties,
		Tolerance:    *tolerance,
	}, f)
	if err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}

	info, err := os.Stat(*out)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("wrote %s: %d bytes; %d countries, %d states and provinces, %d counties; %d of %d points kept\n",
		*out, info.Size(), stats.Countries, stats.Subdivisions, stats.Counties, stats.PointsOut, stats.PointsIn)
	if len(stats.SkippedCounties) > 0 {
		fmt.Printf("skipped counties with no linkable state: %v\n", stats.SkippedCounties)
	}
}
