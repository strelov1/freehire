// Package geonames reads the GeoNames dumps the metro generators share, so the place keys one
// writes and the other looks up cannot drift.
package geonames

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	CitiesURL  = "https://download.geonames.org/export/dump/cities1000.zip"
	CitiesFile = "cities1000.txt"

	// statingPopulation matches cmd/gen-cities: only places that large reach the city
	// dictionary, so naming uses the same set and a metro is never named after a place the
	// parser cannot read.
	statingPopulation = 15000
)

// GeoNames geoname-table column indices.
const (
	colName       = 1
	colLat        = 4
	colLon        = 5
	colCountry    = 8
	colAdmin1     = 10
	colAdmin2     = 11
	colPopulation = 14
	minColumns    = 15
)

// caAdmin1 maps GeoNames' numeric Canadian admin1 codes to postal codes, the form
// the location parser reads. US admin1 codes are already postal.
var caAdmin1 = map[string]string{
	"01": "AB", "02": "BC", "03": "MB", "04": "NB", "05": "NL", "07": "NS",
	"08": "ON", "09": "PE", "10": "QC", "11": "SK", "12": "YT", "13": "NT", "14": "NU",
}

// Place is one row of the geoname table.
type Place struct {
	Name, Country string // Country is lowercase
	Admin1        string // postal code for us and ca, else empty
	Lat, Lon      float64
	Pop           int64

	Admin1Code, Admin2Code string // as GeoNames writes them
}

// ParsePlace reads one tab-separated line of the dump. ok is false for a line that is short,
// unnamed, without a country or coordinates, or below the population floor.
func ParsePlace(line string) (Place, bool) {
	f := strings.Split(line, "\t")
	if len(f) < minColumns || f[colCountry] == "" {
		return Place{}, false
	}
	pop, _ := strconv.ParseInt(f[colPopulation], 10, 64)
	if pop < statingPopulation {
		return Place{}, false
	}
	lat, err1 := strconv.ParseFloat(f[colLat], 64)
	lon, err2 := strconv.ParseFloat(f[colLon], 64)
	if err1 != nil || err2 != nil {
		return Place{}, false
	}
	cc := strings.ToLower(f[colCountry])
	admin1 := ""
	switch cc {
	case "us":
		admin1 = f[colAdmin1]
	case "ca":
		admin1 = caAdmin1[f[colAdmin1]]
	}
	// A GeoNames name can itself carry commas ("Mianzhu, Deyang, Sichuan"); Parse
	// splits a location line on them, so such a key could never match, and a comma
	// in a metro value would shred it in a comma-joined filter. Keep the leading part.
	name, _, _ := strings.Cut(f[colName], ",")
	name = strings.TrimSpace(name)
	if name == "" {
		return Place{}, false
	}
	return Place{
		Name: name, Country: cc, Admin1: admin1, Lat: lat, Lon: lon, Pop: pop,
		Admin1Code: f[colAdmin1], Admin2Code: f[colAdmin2],
	}, true
}

// FetchMember downloads a zip archive and returns the named file in it.
func FetchMember(url, member string) ([]byte, error) {
	c := http.Client{Timeout: 5 * time.Minute}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	for _, f := range zr.File {
		if f.Name == member {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(rc)
		}
	}
	return nil, fmt.Errorf("%s: no member %s", url, member)
}
