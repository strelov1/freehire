package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"path"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"

	"github.com/strelov1/freehire/internal/platform/config"
)

// rebuildFactor is the disk a rebuild takes per byte the live index uses. The new file is larger than the data
// in it, since filling it batch by batch leaves free pages behind: on 2026-12-15 an index using 116 GiB was
// rebuilt into a 160 GiB file.
const rebuildFactor = 1.4

// guardTimeout bounds the guard's two reads together. The run already holds the heavy-index lock here, so a host
// that takes a request and never answers must not keep every other catalogue-wide job waiting.
const guardTimeout = time.Minute

// guardDisk refuses a swap-rebuild that the disk Meilisearch writes to has no room for. A rebuild holds a second
// copy of the index until the swap, so on a tight disk it can fill the volume and take search down with it.
// Refusing up front costs only a staler index, which the drain keeps fresh anyway. MinFreeGB <= 0 disables the
// guard. sizes is search.Client.RebuildSizes.
func guardDisk(ctx context.Context, cfg config.Reindex, sizes func(context.Context) (live, leftover uint64, err error)) error {
	if cfg.MinFreeGB <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, guardTimeout)
	defer cancel()
	free, err := freeSpace(ctx, cfg)
	if err != nil {
		if cfg.MeiliNodeExporterURL != "" {
			return fmt.Errorf("refusing rebuild: cannot read the free space of the Meilisearch host: %w", err)
		}
		// Nobody said where the disk is, as in CI and dev, so there is nothing to protect.
		log.Printf("reindex: disk guard skipped: cannot measure free space on %s (set MEILI_NODE_EXPORTER_URL if Meilisearch runs on another host): %v", cfg.MeiliDataDir, err)
		return nil
	}
	live, leftover, err := sizes(ctx)
	if err != nil {
		return err
	}
	if need := max(float64(cfg.MinFreeGB), gib(live)*rebuildFactor); gib(free) < need {
		// The rebuild drops a killed run's leftover before it writes, but that space cannot count as free:
		// Meilisearch reports an index deleted before its file is gone.
		hint := ""
		if leftover > 0 {
			hint = fmt.Sprintf("; a killed run left %.0f GiB in jobs_rebuild, delete that index and start again", gib(leftover))
		}
		return fmt.Errorf("refusing rebuild: it needs %.0f GiB on %s and %.0f GiB are free (the live index uses %.0f GiB, the floor REINDEX_MIN_FREE_GB is %d GiB)%s",
			need, cfg.MeiliDataDir, gib(free), gib(live), cfg.MinFreeGB, hint)
	}
	return nil
}

func gib(bytes uint64) float64 { return float64(bytes) / (1 << 30) }

// freeSpace is what a non-root writer, such as Meilisearch, can still use on the volume holding
// cfg.MeiliDataDir: on this host, or on the one whose node_exporter is configured.
func freeSpace(ctx context.Context, cfg config.Reindex) (uint64, error) {
	if cfg.MeiliNodeExporterURL != "" {
		return exporterFree(ctx, cfg.MeiliNodeExporterURL, cfg.MeiliDataDir)
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(cfg.MeiliDataDir, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}

// exporterFree reads the free space of the filesystem holding dir from the node_exporter at url.
func exporterFree(ctx context.Context, url, dir string) (uint64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("%s: status %d", url, resp.StatusCode)
	}
	parser := expfmt.NewTextParser(model.UTF8Validation)
	families, err := parser.TextToMetricFamilies(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", url, err)
	}
	byMount := func(metric string) map[string]float64 {
		values := map[string]float64{}
		for _, m := range families[metric].GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "mountpoint" {
					values[l.GetValue()] = m.GetGauge().GetValue()
				}
			}
		}
		return values
	}
	// The deepest mount point above dir is the filesystem dir is on. device_error lists them all, avail_bytes leaves
	// out one node_exporter failed to read, and then the free space of its parent must not stand in.
	var mount string
	for m := range byMount("node_filesystem_device_error") {
		if len(m) > len(mount) && holds(m, path.Clean(dir)) {
			mount = m
		}
	}
	free, ok := byMount("node_filesystem_avail_bytes")[mount]
	if !ok {
		return 0, fmt.Errorf("%s: no free space reported for the filesystem of %s", url, dir)
	}
	return uint64(free), nil
}

// holds reports whether dir is mount or lies under it.
func holds(mount, dir string) bool {
	return dir == mount || strings.HasPrefix(dir, strings.TrimSuffix(mount, "/")+"/")
}
