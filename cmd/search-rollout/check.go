package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"

	"github.com/strelov1/freehire/internal/search/rollout"
)

// required is what every engine in an upgrade needs, whatever the releases ask
// for. One without write_fence cannot refuse a replaced writer, one without
// unfenced_epoch takes the gateway's delayed writes after a detach, one without
// process_identity hides a restore, and one without rebuild_publish cannot put
// a standby's build live.
var required = []string{"write_fence", "unfenced_epoch", "process_identity", "drain_guard", "drain_audit",
	"rebuild_publish", "numeric_facets", "empty_null_filters"}

// PostgreSQL allows COLUMN to be omitted. Match a bare DROP only as a
// complete ALTER TABLE action, so DROP INDEX and ALTER ... DROP DEFAULT pass.
const (
	sqlName     = `(?:[\pL_][\pL\pN_$]*|"(?:[^"]|"")+")`
	tableAction = `(?:\balter\s+table\s+(?:if\s+exists\s+)?(?:only\s+)?` +
		sqlName + `(?:\s*\.\s*` + sqlName + `)*(?:\s*\*)?\s+|,\s*)`
)

// Schema changes an older release cannot survive. They belong after it is gone.
var destructive = regexp.MustCompile(`(?i)\b(drop\s+(table|column|type|schema)|rename\s+(to|column|` + sqlName + `\s+to)|` +
	`truncate|alter\s+column\s+\S+\s+(set\s+data\s+)?type)\b|` +
	tableAction + `drop\s+(?:if\s+exists\s+)?` + sqlName + `(?:\s+(?:cascade|restrict))?\s*([,;]|$)`)

type finding struct {
	ok           bool
	name, detail string
}

type report []finding

func (r *report) add(ok bool, name, format string, args ...any) {
	*r = append(*r, finding{ok, name, fmt.Sprintf(format, args...)})
}

func (r report) failed() []string {
	var out []string
	for _, f := range r {
		if !f.ok {
			out = append(out, f.name+": "+f.detail)
		}
	}
	return out
}

func (r report) print(w io.Writer) {
	for _, f := range r {
		status := "ok  "
		if !f.ok {
			status = "FAIL"
		}
		_, _ = fmt.Fprintf(w, "%s %-28s %s\n", status, f.name, f.detail)
	}
}

// check compares two releases before anything about the handoff relies on them.
func check(ctx context.Context, q rollout.Querier, manifest rollout.Manifest, from, to string) report {
	var out report
	releases := map[string]rollout.Release{}
	for _, name := range []string{from, to} {
		release, err := manifest.Release(name)
		if err != nil {
			out.add(false, "manifest", "%v", err)
			return out
		}
		releases[name] = release
	}
	if from == to {
		out.add(false, "manifest", "from and to are the same release")
		return out
	}
	features := slices.Clone(required)
	for _, name := range []string{from, to} {
		features = append(features, releases[name].Requires...)
	}
	slices.Sort(features)
	features = slices.Compact(features)

	caps := map[string]rollout.Capabilities{}
	for _, name := range []string{from, to} {
		release := releases[name]
		checkArtifacts(&out, name, release)
		engine, err := manifest.Engine(name)
		if err != nil {
			out.add(false, name+" engine", "%v", err)
			continue
		}
		c, err := engine.Capabilities(ctx)
		if err != nil {
			out.add(false, name+" engine", "%v", err)
			continue
		}
		caps[name] = c
		out.add(true, name+" engine", "%s %s at %s", c.Engine, c.Version, release.HTTP)
		var missing []string
		for _, feature := range features {
			if !c.Has(feature) {
				missing = append(missing, feature)
			}
		}
		out.add(len(missing) == 0, name+" features", "missing %v of %v", missing, features)
		out.add(c.GuardDrain && !c.ReadOnly, name+" mode", "guardDrain=%t readOnly=%t", c.GuardDrain, c.ReadOnly)
		// The release's clients encode profile vectors in this order.
		want, err := registryDigest(release.Registry)
		out.add(err == nil && want == c.RegistrySHA256, name+" registry", "engine %.12s, release %.12s %v", c.RegistrySHA256, want, errorText(err))
	}

	a, b := releases[from], releases[to]
	out.add(a.HTTP != b.HTTP && a.Native != b.Native, "endpoints", "separate HTTP and native listeners")
	keyA, errA := manifest.Key(from)
	keyB, errB := manifest.Key(to)
	out.add(errA == nil && errB == nil && keyA != keyB && a.KeyEnv != b.KeyEnv, "keys", "distinct engine keys in %s and %s", a.KeyEnv, b.KeyEnv)

	source, ok1 := caps[from]
	target, ok2 := caps[to]
	if ok1 && ok2 {
		out.add(source.State.ID != target.State.ID, "state", "separate state directories")
		// Profile vectors are positional over the skill list and nothing converts
		// them, so both engines must read one list.
		out.add(source.RegistrySHA256 != "" && source.RegistrySHA256 == target.RegistrySHA256, "skill registry",
			"%s %.12s, %s %.12s", from, source.RegistrySHA256, to, target.RegistrySHA256)
		for kind, projection := range source.Projection {
			var lost []string
			for _, field := range projection.Filterable {
				if !slices.Contains(target.Projection[kind].Filterable, field) {
					lost = append(lost, "filter "+field)
				}
			}
			for _, field := range projection.Sortable {
				if !slices.Contains(target.Projection[kind].Sortable, field) {
					lost = append(lost, "sort "+field)
				}
			}
			out.add(len(lost) == 0, kind+" projection", "%s drops %v", to, lost)
		}
	}
	checkDatabase(ctx, &out, q, a, b)
	return out
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func checkArtifacts(out *report, name string, release rollout.Release) {
	for _, artifact := range []struct{ kind, path, want string }{
		{"engine binary", release.Engine, release.EngineSHA256},
		{"app binary", release.App, release.AppSHA256},
	} {
		if artifact.want == "" {
			continue
		}
		got, err := fileDigest(artifact.path)
		out.add(err == nil && strings.EqualFold(got, artifact.want), name+" "+artifact.kind, "%.12s, manifest %.12s %s", got, artifact.want, errorText(err))
	}
}

func fileDigest(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // the operator's manifest names the file
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// registryDigest reads the skill list the way the engine does.
func registryDigest(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the operator's manifest names the file
	if err != nil {
		return "", err
	}
	_, list, found := strings.Cut(string(data), "var registry = []string{")
	if !found {
		return "", errors.New("missing skill registry")
	}
	list, _, found = strings.Cut(list, "}")
	if !found {
		return "", errors.New("unterminated skill registry")
	}
	var names []string
	for _, line := range strings.Split(list, "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		var name string
		if err := json.Unmarshal([]byte(strings.TrimRight(line, ",")), &name); err != nil {
			return "", err
		}
		names = append(names, name)
	}
	sum := sha256.Sum256([]byte(strings.Join(names, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

// checkDatabase requires every migration of both releases applied, and refuses
// newer migrations that would break the release still serving.
func checkDatabase(ctx context.Context, out *report, q rollout.Querier, from, to rollout.Release) {
	var installed bool
	err := q.QueryRow(ctx, `SELECT to_regclass('searchdb_origin') IS NOT NULL AND to_regclass('searchdb_acked') IS NOT NULL
		AND to_regclass('searchdb_dirty') IS NOT NULL AND to_regclass('searchdb_hidden') IS NOT NULL
		AND to_regclass('searchdb_hidden_total') IS NOT NULL AND to_regclass('searchdb_writes') IS NOT NULL`).Scan(&installed)
	out.add(err == nil && installed, "source schema", "apply the SearchDB migrations %s", errorText(err))
	if from.Migrations == "" && to.Migrations == "" {
		return
	}
	if from.Migrations == "" || to.Migrations == "" {
		out.add(false, "migrations", "declare migrations for both releases")
		return
	}
	rows, err := q.Query(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		out.add(false, "migrations", "%v", err)
		return
	}
	applied := map[string]bool{}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			out.add(false, "migrations", "%v", err)
			return
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		out.add(false, "migrations", "%v", err)
		return
	}
	old, err := migrations(from.Migrations)
	if err != nil {
		out.add(false, "migrations", "%v", err)
		return
	}
	new_, err := migrations(to.Migrations)
	if err != nil {
		out.add(false, "migrations", "%v", err)
		return
	}
	var pending, breaking []string
	for _, name := range append(slices.Clone(old), new_...) {
		if !applied[name] {
			pending = append(pending, name)
		}
	}
	// Whichever release is newer, its additions must leave the other one working.
	for _, side := range []struct {
		dir    string
		added  []string
		others []string
	}{{to.Migrations, new_, old}, {from.Migrations, old, new_}} {
		for _, name := range side.added {
			if slices.Contains(side.others, name) {
				continue
			}
			data, err := os.ReadFile(filepath.Join(side.dir, name)) //nolint:gosec // the operator's manifest names the directory
			if err != nil {
				out.add(false, "migrations", "%v", err)
				return
			}
			if found := destructive.FindString(stripComments(string(data))); found != "" {
				breaking = append(breaking, fmt.Sprintf("%s (%s)", name, found))
			}
		}
	}
	slices.Sort(pending)
	pending = slices.Compact(pending)
	out.add(len(pending) == 0, "migrations", "not applied: %v", pending)
	out.add(len(breaking) == 0, "schema compatibility", "destructive changes between releases: %v", breaking)
}

func migrations(dir string) ([]string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.sql"))
	if err != nil || len(paths) == 0 {
		return nil, fmt.Errorf("no migrations in %s", dir)
	}
	names := make([]string, len(paths))
	for i, path := range paths {
		names[i] = filepath.Base(path)
	}
	return names, nil
}

var sqlComments = regexp.MustCompile(`(?s)--[^\n]*|/\*.*?\*/`)

func stripComments(sql string) string { return sqlComments.ReplaceAllString(sql, " ") }
