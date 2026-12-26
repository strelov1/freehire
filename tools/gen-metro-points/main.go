// Command gen-metro-points writes web/src/lib/data/metroPoints.json: one map point for
// every metro value in internal/dict/location/metros.tsv, so the job map can place the
// `metros` facet distribution without a geocoder.
//
// A metro's point is the place that names it (the most populous member whose name opens
// the metro label: "Paris" for "Paris (FR)", "Springfield" for "Springfield IL (US)").
// A metro named by an override ("Ruhr", "San Francisco Bay Area") has no such member and
// takes the population-weighted centroid of its members instead.
//
// Membership is read from the committed metros.tsv rather than recomputed from GHS-FUA, so
// the points always match the metro values the index serves. Coordinates come from the
// GeoNames cities1000 dump (CC BY 4.0). Run by hand (`make gen-metro-points`) after
// `make gen-metros`; the output is committed so the build never depends on it.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/strelov1/freehire/internal/dict/location"
	"github.com/strelov1/freehire/tools/internal/geonames"
)

const (
	metrosPath = "../internal/dict/location/metros.tsv"
	outputPath = "../web/src/lib/data/metroPoints.json"
)

// place is one GeoNames row that belongs to a metro.
type place struct {
	name     string
	lat, lon float64
	pop      int64
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gen-metro-points:", err)
		os.Exit(1)
	}
}

func run() error {
	tsv, err := os.ReadFile(metrosPath)
	if err != nil {
		return err
	}
	membership := readMembership(tsv)
	gn, err := geonames.FetchMember(geonames.CitiesURL, geonames.CitiesFile)
	if err != nil {
		return err
	}
	members, err := collectMembers(gn, membership)
	if err != nil {
		return err
	}
	points := pointsFor(members)
	missing := 0
	for _, metros := range membership {
		for _, m := range metros {
			if _, ok := points[m]; !ok {
				missing++
			}
		}
	}
	fmt.Fprintf(os.Stderr, "gen-metro-points: %d metros placed, %d membership rows unmatched\n", len(points), missing)
	return writeJSON(outputPath, points)
}

// key is how metros.tsv identifies a place: lowercase name, country, US/CA admin1.
func key(name, country, admin1 string) string {
	return strings.ToLower(name) + "\t" + country + "\t" + admin1
}

// readMembership maps each place key to the metros it lies in, each metro named as the
// index serves it (location.MetroLabel), so two TSV labels that fold to one value
// ("Aurangābād (IN)", "Aurangabad (IN)") pool their members into one point. A key shared
// by two places in different metros lists both, and such a place is skipped: it cannot
// be told apart by key alone.
func readMembership(tsv []byte) map[string][]string {
	out := map[string][]string{}
	sc := bufio.NewScanner(bytes.NewReader(tsv))
	for sc.Scan() {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 || f[3] == "" {
			continue
		}
		k := f[0] + "\t" + f[1] + "\t" + f[2]
		metro := location.MetroLabel(f[3], f[1])
		if !slices.Contains(out[k], metro) {
			out[k] = append(out[k], metro)
		}
	}
	return out
}

// collectMembers groups the dump's places by the one metro their key names.
func collectMembers(txt []byte, membership map[string][]string) (map[string][]place, error) {
	out := map[string][]place{}
	sc := bufio.NewScanner(bytes.NewReader(txt))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		p, ok := geonames.ParsePlace(sc.Text())
		if !ok {
			continue
		}
		name, cc := p.Name, p.Country
		metros := membership[key(name, cc, p.Admin1)]
		if len(metros) != 1 {
			continue
		}
		// The metro label is folded for India; fold the place name the same way so
		// namingPlace still finds "Rājkot" for "Rajkot (IN)".
		if cc == "in" {
			name = metroName(location.MetroLabel(name+" (IN)", cc))
		}
		out[metros[0]] = append(out[metros[0]], place{name: name, lat: p.Lat, lon: p.Lon, pop: p.Pop})
	}
	return out, sc.Err()
}

// pointsFor picks each metro's point: its naming place, else the weighted centroid.
func pointsFor(members map[string][]place) map[string][2]float64 {
	out := make(map[string][2]float64, len(members))
	for metro, ps := range members {
		if p, ok := namingPlace(metro, ps); ok {
			out[metro] = [2]float64{p.lon, p.lat}
			continue
		}
		out[metro] = centroid(ps)
	}
	return out
}

// namingPlace returns the most populous member whose name opens the metro's label
// ("Springfield IL (US)" → label "Springfield IL" → a member named "Springfield").
func namingPlace(metro string, ps []place) (place, bool) {
	label := strings.ToLower(metroName(metro))
	var best place
	found := false
	for _, p := range ps {
		n := strings.ToLower(p.name)
		if label != n && !strings.HasPrefix(label, n+" ") {
			continue
		}
		if !found || p.pop > best.pop {
			best, found = p, true
		}
	}
	return best, found
}

// metroName drops the country suffix: "Paris (FR)" → "Paris".
func metroName(metro string) string {
	if i := strings.LastIndex(metro, " ("); i > 0 {
		return metro[:i]
	}
	return metro
}

// centroid is the population-weighted mean position, as [lon, lat]. Metros are small
// enough that averaging degrees is accurate; none straddles the antimeridian.
func centroid(ps []place) [2]float64 {
	var lat, lon, w float64
	for _, p := range ps {
		weight := float64(p.pop)
		lat += p.lat * weight
		lon += p.lon * weight
		w += weight
	}
	return [2]float64{lon / w, lat / w}
}

// writeJSON writes metro → [lon, lat] rounded to 3 decimals (about 100 m), sorted by key
// so the diff is stable.
func writeJSON(path string, points map[string][2]float64) error {
	keys := slices.Sorted(maps.Keys(points))
	var b strings.Builder
	b.WriteString("{\n")
	for i, k := range keys {
		name, err := json.Marshal(k)
		if err != nil {
			return err
		}
		p := points[k]
		fmt.Fprintf(&b, "%s:[%s,%s]", name, round3(p[0]), round3(p[1]))
		if i < len(keys)-1 {
			b.WriteByte(',')
		}
		b.WriteByte('\n')
	}
	b.WriteString("}\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func round3(v float64) string {
	return strconv.FormatFloat(math.Round(v*1000)/1000, 'f', -1, 64)
}
