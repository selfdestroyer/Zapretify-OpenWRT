package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBenchmarkPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	benchmark := &strategyBenchmark{
		running:     true,
		current:     2,
		total:       23,
		currentName: "Test strategy",
		statePath:   path,
		results: []strategyResult{{
			ID: "general", Name: "General", SuccessCount: 1, TotalCount: 1,
			Latency:  25 * time.Millisecond,
			Services: []serviceResult{{Name: "Example", Success: true, Latency: 25 * time.Millisecond}},
		}},
	}
	if err := benchmark.persist(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot benchmarkSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		t.Fatal(err)
	}
	if !snapshot.Running || snapshot.Current != 2 || snapshot.Total != 23 {
		t.Fatalf("unexpected progress: %#v", snapshot)
	}
	if len(snapshot.Results) != 1 || snapshot.Results[0].Latency != 25*time.Millisecond {
		t.Fatalf("unexpected results: %#v", snapshot.Results)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("state permissions are %o, want 600", info.Mode().Perm())
	}
}
