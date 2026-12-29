package rollout

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/strelov1/freehire/internal/platform/json"
	"github.com/strelov1/freehire/internal/platform/regexp"
)

// Release is one side of an upgrade: its engine and the clients built with it.
type Release struct {
	HTTP   string `json:"http"`   // engine base URL, reachable only by the gateway and coordinator
	Native string `json:"native"` // engine binary protocol address
	KeyEnv string `json:"keyEnv"` // environment variable holding the engine key

	// Features the API and workers of this release need from any engine they read.
	Requires []string `json:"requires"`

	Engine       string `json:"engine,omitempty"` // engine binary, hashed against EngineSHA256
	EngineSHA256 string `json:"engineSha256,omitempty"`
	App          string `json:"app,omitempty"` // search-drain binary, hashed against AppSHA256
	AppSHA256    string `json:"appSha256,omitempty"`
	Registry     string `json:"registry,omitempty"`   // internal/dict/skillvec/registry.go
	Migrations   string `json:"migrations,omitempty"` // migrations directory of this release
}

// Manifest names the releases by the identifiers workers pass as FREEHIRE_SEARCHDB_RELEASE.
type Manifest struct {
	Releases map[string]Release `json:"releases"`
}

var releaseName = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// ValidReleaseName matches the searchdb_target.release constraint.
func ValidReleaseName(name string) bool { return releaseName.MatchString(name) }

// ReadManifest rejects unknown fields, so a mistyped requirement cannot vanish.
func ReadManifest(path string) (Manifest, error) {
	var m Manifest
	data, err := os.ReadFile(path) //nolint:gosec // the operator names the manifest
	if err != nil {
		return m, fmt.Errorf("read manifest: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, fmt.Errorf("parse manifest: %w", err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return m, errors.New("parse manifest: unexpected trailing data")
	}
	if n := len(m.Releases); n < 1 || n > TaskIDSpace {
		return m, fmt.Errorf("manifest needs 1 to %d releases, has %d", TaskIDSpace, n)
	}
	for name, r := range m.Releases {
		if !ValidReleaseName(name) {
			return m, fmt.Errorf("invalid release name %q", name)
		}
		if r.HTTP == "" || r.Native == "" || r.KeyEnv == "" {
			return m, fmt.Errorf("release %q needs http, native and keyEnv", name)
		}
	}
	return m, nil
}

// TaskIDSpace bounds the releases a gateway encodes into task IDs.
const TaskIDSpace = 16

// Names lists releases in a stable order.
func (m Manifest) Names() []string {
	names := make([]string, 0, len(m.Releases))
	for name := range m.Releases {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Release returns a named release.
func (m Manifest) Release(name string) (Release, error) {
	r, ok := m.Releases[name]
	if !ok {
		return r, fmt.Errorf("release %q is not in the manifest", name)
	}
	return r, nil
}

// Key reads the engine key of a release from its environment variable.
func (m Manifest) Key(name string) (string, error) {
	r, err := m.Release(name)
	if err != nil {
		return "", err
	}
	key := os.Getenv(r.KeyEnv)
	if key == "" {
		return "", fmt.Errorf("release %q: set %s to its engine key", name, r.KeyEnv)
	}
	return key, nil
}

// Capabilities is an engine's GET /capabilities.
type Capabilities struct {
	Engine         string   `json:"engine"`
	Version        string   `json:"version"`
	Features       []string `json:"features"`
	RegistrySHA256 string   `json:"registrySha256"`
	GuardDrain     bool     `json:"guardDrain"`
	ReadOnly       bool     `json:"readOnly"`
	Projection     map[string]struct {
		Filterable []string `json:"filterable"`
		Sortable   []string `json:"sortable"`
	} `json:"projection"`
	State struct {
		ID    string `json:"id"`
		Tasks int64  `json:"tasks"`
		// Opened is Tasks as it was when the engine process opened the state.
		Opened int64 `json:"opened"`
	} `json:"state"`
	// Instance names the engine process; a restart changes it.
	Instance string `json:"instance"`
	Fence    uint64 `json:"fence"`
	// Retired is the highest token the engine refuses since a detach.
	Retired uint64 `json:"retired"`
}

// Has reports a behaviour the engine supports.
func (c Capabilities) Has(feature string) bool { return slices.Contains(c.Features, feature) }

// Engine calls one release's engine directly.
type Engine struct {
	Base, Key string
	Client    *http.Client
}

// Engine connects to a release named in the manifest.
func (m Manifest) Engine(name string) (Engine, error) {
	r, err := m.Release(name)
	if err != nil {
		return Engine{}, err
	}
	key, err := m.Key(name)
	if err != nil {
		return Engine{}, err
	}
	return Engine{Base: strings.TrimRight(r.HTTP, "/"), Key: key, Client: &http.Client{Timeout: 60 * time.Second}}, nil
}

// StatusError is an engine reply other than success.
type StatusError struct {
	Status int
	Body   string
}

func (e *StatusError) Error() string {
	return "engine returned " + strconv.Itoa(e.Status) + ": " + e.Body
}

// Call sends one JSON request and decodes a successful reply into out.
func (e Engine) Call(ctx context.Context, method, path string, header http.Header, body, out any) error {
	var data io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return err
		}
		data = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, e.Base+path, data)
	if err != nil {
		return err
	}
	for name, values := range header {
		req.Header[name] = values
	}
	req.Header.Set("Authorization", "Bearer "+e.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := e.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return &StatusError{Status: resp.StatusCode, Body: string(text)}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(out)
}

// ErrNoCapabilities marks an engine older than the blue-green protocol.
var ErrNoCapabilities = errors.New("engine has no /capabilities: it predates the blue-green protocol and needs a maintenance window")

// Capabilities reads what the engine supports.
func (e Engine) Capabilities(ctx context.Context) (Capabilities, error) {
	var c Capabilities
	err := e.Call(ctx, http.MethodGet, "/capabilities", nil, nil, &c)
	var status *StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return c, ErrNoCapabilities
	}
	return c, err
}

// Fence cuts off every write below token, waiting for the ones admitted earlier.
func (e Engine) Fence(ctx context.Context, token uint64) error {
	return e.Call(ctx, http.MethodPost, "/fence", nil, map[string]uint64{"token": token}, nil)
}
