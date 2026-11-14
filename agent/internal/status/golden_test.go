package status

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var update = flag.Bool("update", false, "regenerate status golden files")

func TestGoldenStatusDocuments(t *testing.T) {
	healthy := healthyProbes(t)
	// Hardware detection is not on this branch, so the daemon omits the section.
	healthy.Hardware = nil

	degraded := healthyProbes(t)
	degraded.Frigate = FrigateProbeFunc(func(context.Context) FrigateObservation {
		return FrigateObservation{LastError: "dial tcp 127.0.0.1:5000: connect: connection refused"}
	})
	degraded.Storage = StorageProbeFunc(func(context.Context, string) StorageObservation {
		return StorageObservation{LastError: "stat /var/lib/bittern/media: no such file or directory"}
	})
	degraded.Hardware = nil

	cases := []struct {
		name   string
		probes Probes
		golden string
	}{
		{name: "healthy", probes: healthy, golden: "testdata/golden/healthy.json"},
		{name: "degraded", probes: degraded, golden: "testdata/golden/degraded.json"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			document := newTestBuilder(t, testCase.probes).Build(context.Background())
			data, err := json.MarshalIndent(document, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			data = append(data, '\n')

			if *update {
				if err := os.MkdirAll(filepath.Dir(testCase.golden), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(testCase.golden, data, 0o644); err != nil {
					t.Fatal(err)
				}
			}

			expected, err := os.ReadFile(testCase.golden)
			if err != nil {
				t.Fatalf("read golden (run go test ./internal/status -update to generate): %v", err)
			}
			if !bytes.Equal(expected, data) {
				t.Fatalf("golden drift for %s (run go test ./internal/status -update to regenerate):\n%s",
					testCase.golden, data)
			}
		})
	}
}
