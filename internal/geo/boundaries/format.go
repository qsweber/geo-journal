// Package boundaries is the format of the boundary data the geo package embeds, and the code
// that builds it from Natural Earth GeoJSON.
package boundaries

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"math"
)

// CoordScale converts degrees to the fixed-point integers the boundary data is stored in:
// 1e-4 degrees, about 11 metres, finer than Natural Earth's 1:10m boundaries are accurate.
const CoordScale = 1e4

// Region is one feature of one level of the boundary data: a country, a state or province, or
// a county.
type Region struct {
	// Code is the region's standard code: ISO 3166-1 alpha-2 for a country, ISO 3166-2 for a
	// state or province, the 5-digit FIPS code for a US county. Empty when the region has none.
	Code string
	// NEID is Natural Earth's own identifier for the region, which every region has:
	// ADM0_A3 for a country, adm1_code for a state or province, FIPS for a county.
	NEID string
	Name string
	// Continent is the country's continent code (countries only; empty for open-ocean islands).
	Continent string
	// Parent indexes the level above: a state's country, a county's state. -1 for countries.
	Parent int
	// BBox is the region's bounding box, [minX, minY, maxX, maxY] in fixed-point degrees.
	BBox [4]int32
	// Rings are the region's polygon rings, outer rings and holes alike, each encoded by
	// EncodeRing. A point is inside the region if it is inside an odd number of them.
	Rings [][]byte
}

// Dataset is the whole boundary file.
type Dataset struct {
	// Source names the data the file was built from, e.g. "naturalearth-v5.1.2".
	Source string
	// Countries holds every country. Most have no rings: a point's country is found through
	// its state or province, and only countries that have none carry their own shapes.
	Countries    []Region
	Subdivisions []Region
	Counties     []Region
}

// EncodeRing stores a ring's points, as fixed-point x, y pairs, as zigzag varint deltas: the
// points are close together, so most deltas fit in one or two bytes.
func EncodeRing(points []int32) []byte {
	buf := make([]byte, 0, len(points)*2)
	var prevX, prevY int32
	for i := 0; i+1 < len(points); i += 2 {
		buf = binary.AppendVarint(buf, int64(points[i]-prevX))
		buf = binary.AppendVarint(buf, int64(points[i+1]-prevY))
		prevX, prevY = points[i], points[i+1]
	}
	return buf
}

// DecodeRing reverses EncodeRing.
func DecodeRing(buf []byte) ([]int32, error) {
	points := make([]int32, 0, len(buf))
	var x, y int64
	for len(buf) > 0 {
		dx, n := binary.Varint(buf)
		if n <= 0 {
			return nil, errors.New("corrupt ring")
		}
		buf = buf[n:]
		dy, n := binary.Varint(buf)
		if n <= 0 {
			return nil, errors.New("corrupt ring")
		}
		buf = buf[n:]
		x += dx
		y += dy
		points = append(points, int32(x), int32(y))
	}
	return points, nil
}

// ToFixed converts degrees to fixed point.
func ToFixed(degrees float64) int32 {
	return int32(math.Round(degrees * CoordScale))
}

// Write gzips and gob-encodes the dataset.
func Write(w io.Writer, ds *Dataset) error {
	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	if err := gob.NewEncoder(zw).Encode(ds); err != nil {
		return err
	}
	return zw.Close()
}

// Read reverses Write.
func Read(data []byte) (*Dataset, error) {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read boundary data: %w", err)
	}
	var ds Dataset
	if err := gob.NewDecoder(zr).Decode(&ds); err != nil {
		return nil, fmt.Errorf("decode boundary data: %w", err)
	}
	return &ds, nil
}
