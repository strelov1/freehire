package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/strelov1/freehire/internal/platform/config"
)

const giB = uint64(1) << 30

// meiliHost serves what the node_exporter on the Meilisearch host does: 100 GiB free on /, and no free space for
// /failed, which it could not read.
func meiliHost(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `# HELP node_filesystem_avail_bytes Filesystem space available to non-root users in bytes.
# TYPE node_filesystem_avail_bytes gauge
node_filesystem_avail_bytes{device="/dev/md0",fstype="vfat",mountpoint="/boot/efi"} 2.67747328e+08
node_filesystem_avail_bytes{device="/dev/md3",fstype="ext4",mountpoint="/"} 1.073741824e+11
node_filesystem_avail_bytes{device="/dev/sdb",fstype="ext4",mountpoint="/data"} 5.36870912e+10
node_filesystem_avail_bytes{device="/dev/sdc",fstype="ext4",mountpoint="/data-old"} 1024
# HELP node_filesystem_device_error Whether an error occurred while getting statistics for the given device.
# TYPE node_filesystem_device_error gauge
node_filesystem_device_error{device="/dev/md0",fstype="vfat",mountpoint="/boot/efi"} 0
node_filesystem_device_error{device="/dev/md3",fstype="ext4",mountpoint="/"} 0
node_filesystem_device_error{device="/dev/sdb",fstype="ext4",mountpoint="/data"} 0
node_filesystem_device_error{device="/dev/sdc",fstype="ext4",mountpoint="/data-old"} 0
node_filesystem_device_error{device="/dev/sdd",fstype="ext4",mountpoint="/failed"} 1
`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func sizes(live, leftover uint64) func(context.Context) (uint64, uint64, error) {
	return func(context.Context) (uint64, uint64, error) { return live, leftover, nil }
}

func TestGuardDisk(t *testing.T) {
	for _, tt := range []struct {
		name           string
		floorGB        int
		live, leftover uint64
		refused        string // a part of the refusal; empty means the rebuild may start
	}{
		{"room for the second copy", 70, 71 * giB, 0, ""},
		{"the second copy does not fit", 70, 80 * giB, 0, "it needs 112 GiB on /var/lib/freehire/meili and 100 GiB are free"},
		{"a killed run's leftover does not count as free", 70, 80 * giB, 12 * giB, "a killed run left 12 GiB in jobs_rebuild, delete that index"},
		{"a leftover is no reason to refuse", 70, 71 * giB, 12 * giB, ""},
		{"a small index still needs the floor", 101, giB, 0, "it needs 101 GiB"},
		{"floor 0 disables the guard", 0, 1000 * giB, 0, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config.Reindex{MeiliDataDir: "/var/lib/freehire/meili", MinFreeGB: tt.floorGB, MeiliNodeExporterURL: meiliHost(t)}

			err := guardDisk(t.Context(), cfg, sizes(tt.live, tt.leftover))

			switch {
			case tt.refused == "" && err != nil:
				t.Errorf("refused: %v", err)
			case tt.refused != "" && (err == nil || !strings.Contains(err.Error(), tt.refused)):
				t.Errorf("err = %v, want a refusal saying %q", err, tt.refused)
			}
		})
	}
}

// Once the disk's host is configured, a rebuild that cannot see that disk must not start: this
// guard was off for a month after Meilisearch moved, because a failed measurement let it pass.
func TestGuardDisk_RefusesWhenTheConfiguredHostCannotBeRead(t *testing.T) {
	down := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(down.Close)
	for name, cfg := range map[string]config.Reindex{
		"exporter answers an error":  {MeiliDataDir: "/var/lib/freehire/meili", MinFreeGB: 70, MeiliNodeExporterURL: down.URL},
		"no such filesystem":         {MeiliDataDir: "relative/path", MinFreeGB: 70, MeiliNodeExporterURL: meiliHost(t)},
		"it failed to read the disk": {MeiliDataDir: "/failed/meili", MinFreeGB: 70, MeiliNodeExporterURL: meiliHost(t)},
	} {
		t.Run(name, func(t *testing.T) {
			if err := guardDisk(t.Context(), cfg, sizes(giB, 0)); err == nil {
				t.Error("the rebuild may start without knowing the free space")
			}
		})
	}
}

// CI and dev name no exporter and have no such directory; the guard must not block them.
func TestGuardDisk_SkipsAnUnknownLocalDisk(t *testing.T) {
	cfg := config.Reindex{MeiliDataDir: t.TempDir() + "/absent", MinFreeGB: 70}

	if err := guardDisk(t.Context(), cfg, sizes(1000*giB, 0)); err != nil {
		t.Errorf("refused: %v", err)
	}
}

func TestGuardDisk_MeasuresTheLocalDisk(t *testing.T) {
	cfg := config.Reindex{MeiliDataDir: t.TempDir(), MinFreeGB: 1 << 30}

	if err := guardDisk(t.Context(), cfg, sizes(0, 0)); err == nil {
		t.Error("an exbibyte floor let the rebuild start")
	}
}

func TestGuardDisk_RefusesWhenTheIndexSizeIsUnknown(t *testing.T) {
	cfg := config.Reindex{MeiliDataDir: "/var/lib/freehire/meili", MinFreeGB: 70, MeiliNodeExporterURL: meiliHost(t)}
	boom := errors.New("engine down")

	err := guardDisk(t.Context(), cfg, func(context.Context) (uint64, uint64, error) { return 0, 0, boom })

	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want %v", err, boom)
	}
}

func TestGuardDisk_GivesUpOnAnEngineThatNeverAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := config.Reindex{MeiliDataDir: t.TempDir(), MinFreeGB: 1}

		err := guardDisk(t.Context(), cfg, func(ctx context.Context) (uint64, uint64, error) {
			<-ctx.Done()
			return 0, 0, ctx.Err()
		})

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("err = %v, want the guard's own deadline", err)
		}
	})
}

func TestExporterFree_PicksTheFilesystemHoldingTheDir(t *testing.T) {
	url := meiliHost(t)
	for dir, want := range map[string]uint64{
		"/var/lib/freehire/meili": 100 * giB, // on /
		"/data":                   50 * giB,
		"/data/meili":             50 * giB,
		"/data-new/meili":         100 * giB, // not under /data
		"/data/../var/lib/meili":  100 * giB, // nor is this one
	} {
		got, err := exporterFree(t.Context(), url, dir)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if got != want {
			t.Errorf("%s: %d GiB free, want %d", dir, got>>30, want>>30)
		}
	}
}
