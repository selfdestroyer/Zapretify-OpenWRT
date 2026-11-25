package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRankStrategyResultsByServicesThenLatency(t *testing.T) {
	results := []strategyResult{
		{ID: "slow", SuccessCount: 3, Latency: 900 * time.Millisecond},
		{ID: "fewer", SuccessCount: 2, Latency: time.Millisecond},
		{ID: "fast", SuccessCount: 3, Latency: 100 * time.Millisecond},
		{ID: "failed", SuccessCount: 0},
	}
	rankStrategyResults(results)
	want := []string{"fast", "slow", "fewer", "failed"}
	for i := range want {
		if results[i].ID != want[i] {
			t.Fatalf("rank %d is %q, want %q", i, results[i].ID, want[i])
		}
	}
}

func TestProbeServiceUsesHTTPReachability(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	ok := probeService(context.Background(), serviceTarget{Name: "OK", URL: server.URL + "/ok"}, time.Second)
	if !ok.Success {
		t.Fatalf("HTTP 404 must count as reachable: %#v", ok)
	}
	failed := probeService(context.Background(), serviceTarget{Name: "Fail", URL: server.URL + "/fail"}, time.Second)
	if failed.Success {
		t.Fatalf("HTTP 502 must not count as reachable: %#v", failed)
	}
}
