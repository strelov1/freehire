// Command gen-metros writes internal/dict/location/metros.tsv: every GeoNames place
// (cities1000, CC BY 4.0) of at least statingPopulation, with the GHS-FUA R2019A
// functional urban area (European Commission JRC, CC BY 4.0) it lies in — or an empty
// metro column when it lies in none, which the loader counts as a value of its own. Run by hand
// (`make gen-metros`); the output is committed so the build never depends on it.
//
//go:generate go run .
package main

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/strelov1/freehire/tools/internal/geonames"
)

const (
	fuaURL     = "https://jeodpp.jrc.ec.europa.eu/ftp/jrc-opendata/GHSL/GHS_FUA_UCDB2015_GLOBE_R2019A/V1-0/GHS_FUA_UCDB2015_GLOBE_R2019A_54009_1K_V1_0.zip"
	fuaFile    = "GHS_FUA_UCDB2015_GLOBE_R2019A_54009_1K_V1_0.gpkg"
	fuaTable   = "GHS_FUA_UCDB2015_GLOBE_R2019A_54009_1K_V1_0"
	outputPath = "../internal/dict/location/metros.tsv"

	admin1URL = "https://download.geonames.org/export/dump/admin1CodesASCII.txt"
	admin2URL = "https://download.geonames.org/export/dump/admin2Codes.txt"
)

// metroOverrides renames a FUA whose most-populous-place name misleads a job seeker.
// Key: eFUA_ID. Each entry says why.
var metroOverrides = map[int]string{
	// The Bay Area FUA's largest city is San Jose, but "San Jose area" for a posting in
	// San Francisco or Oakland reads as the wrong place.
	1255: "San Francisco Bay Area",
	// Largest place is Quezon City, a district of Metro Manila.
	2845: "Manila",
	// Largest place is Kanayannur, the municipality that makes up most of Kochi.
	8900: "Kochi",
	// Essen, Dortmund, Duisburg and neighbours form one conurbation seekers call the Ruhr.
	536: "Ruhr",
	// Al Ahmadi is a Kuwait City suburb; the metro is known as Kuwait City.
	429: "Kuwait City",
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gen-metros:", err)
		os.Exit(1)
	}
}

func run() error {
	tmp, err := os.MkdirTemp("", "gen-metros-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	gn, err := geonames.FetchMember(geonames.CitiesURL, geonames.CitiesFile)
	if err != nil {
		return err
	}
	admin1Names, err := fetchNames(admin1URL)
	if err != nil {
		return err
	}
	admin2Names, err := fetchNames(admin2URL)
	if err != nil {
		return err
	}
	places, err := parsePlaces(gn, admin1Names, admin2Names)
	if err != nil {
		return err
	}
	gpkg, err := geonames.FetchMember(fuaURL, fuaFile)
	if err != nil {
		return err
	}
	gpkgPath := filepath.Join(tmp, fuaFile)
	if err := os.WriteFile(gpkgPath, gpkg, 0o600); err != nil {
		return err
	}
	fuas, err := readFUAs(gpkgPath)
	if err != nil {
		return err
	}
	as := assign(places, fuas)
	pops := map[int]float64{}
	for _, f := range fuas {
		pops[f.id] = f.pop
	}
	names, err := metroNames(as, pops, metroOverrides)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "gen-metros: qualified %d by admin1, %d by admin2\n", qualifyStats["admin1"], qualifyStats["admin2"])
	return writeTSV(outputPath, as, names)
}

// fetchNames reads a GeoNames admin-code table into code → name (the accented column).
func fetchNames(url string) (map[string]string, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, l := range strings.Split(string(raw), "\n") {
		f := strings.Split(l, "\t")
		if len(f) >= 2 {
			out[f[0]] = f[1]
		}
	}
	return out, nil
}

func parsePlaces(txt []byte, admin1Names, admin2Names map[string]string) ([]gnPlace, error) {
	var out []gnPlace
	sc := bufio.NewScanner(bytes.NewReader(txt))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		p, ok := geonames.ParsePlace(sc.Text())
		if !ok {
			continue
		}
		a1 := strings.ToUpper(p.Country) + "." + p.Admin1Code
		out = append(out, gnPlace{
			name: p.Name, country: p.Country, admin1: p.Admin1, lat: p.Lat, lon: p.Lon, pop: p.Pop,
			region:   admin1Names[a1],
			district: admin2Names[a1+"."+p.Admin2Code],
		})
	}
	return out, sc.Err()
}

func readFUAs(path string) ([]fua, error) {
	dbh, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer func() { _ = dbh.Close() }()
	rows, err := dbh.QueryContext(context.Background(), `SELECT CAST(eFUA_ID AS INTEGER), Cntry_ISO, CAST(FUA_p_2015 AS REAL), geom FROM "`+fuaTable+`"`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []fua
	for rows.Next() {
		var id int
		var iso3 string
		var pop float64
		var blob []byte
		if err := rows.Scan(&id, &iso3, &pop, &blob); err != nil {
			return nil, err
		}
		cc, ok := iso3to2[iso3]
		if !ok {
			return nil, fmt.Errorf("FUA %d: unknown country %q — add it to iso3to2", id, iso3)
		}
		g, err := parseGPKG(blob)
		if err != nil {
			return nil, fmt.Errorf("FUA %d: %w", id, err)
		}
		f := fua{id: id, country: cc, pop: pop, geom: g}
		f.minX, f.minY, f.maxX, f.maxY = g.bbox()
		out = append(out, f)
	}
	return out, rows.Err()
}

func writeTSV(path string, as []assigned, names map[int]string) error {
	lines := make([]string, 0, len(as))
	for _, a := range as {
		metro := ""
		if a.fuaID != noFUA {
			metro = names[a.fuaID]
		}
		lines = append(lines, strings.Join([]string{
			strings.ToLower(a.place.name), a.place.country, a.place.admin1, metro,
		}, "\t"))
	}
	sort.Strings(lines)
	lines = slices.Compact(lines)
	var b strings.Builder
	b.WriteString("# Code generated by tools/gen-metros from GeoNames cities1000 and GHS-FUA R2019A (both CC BY 4.0). DO NOT EDIT.\n")
	b.WriteString("# Regenerate with `make gen-metros`. Columns: city-lowercase<TAB>country<TAB>admin1 (us/ca postal, else empty)<TAB>metro value (empty: in no metro)\n")
	for _, l := range lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}
