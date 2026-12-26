package config

import "testing"

func TestLoadIngestScheduler(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want IngestScheduler
	}{
		{"shadow mode by default", nil, IngestScheduler{Cap: 10}},
		{"as set", map[string]string{"APPLY": "1", "CAP": "12", "HEAVY_CAP": "3", "SLICE": "crawl.slice"},
			IngestScheduler{Apply: true, Cap: 12, HeavyCap: 3, Slice: "crawl.slice"}},
		{"a cap that would stop the fleet is raised to one", map[string]string{"CAP": "0", "HEAVY_CAP": "-2"},
			IngestScheduler{Cap: 1}},
		{"only 1 turns launches on", map[string]string{"APPLY": "true"}, IngestScheduler{Cap: 10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, key := range []string{"APPLY", "CAP", "HEAVY_CAP", "SLICE"} {
				t.Setenv("INGEST_SCHEDULER_"+key, tc.env[key])
			}
			if got := LoadIngestScheduler(); got != tc.want {
				t.Errorf("LoadIngestScheduler() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
