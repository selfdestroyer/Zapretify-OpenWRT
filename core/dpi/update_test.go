package dpi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testBatch = `@echo off
start "zapret: test" /min "%BIN%winws.exe" --wf-tcp=80,443 --filter-tcp=80,443 --hostlist="%LISTS%list-general.txt" --dpi-desync=fake --dpi-desync-fake-tls="%BIN%tls_test.bin" --new ^
--filter-tcp=443 --hostlist="%LISTS%list-google.txt" --dpi-desync=fake
`

func TestParseFlowsealBAT(t *testing.T) {
	raw, err := parseFlowsealBAT([]byte(testBatch))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(raw, "--filter-tcp=80,443") || !strings.Contains(raw, "--filter-tcp=443") {
		t.Fatalf("unexpected arguments: %s", raw)
	}
	if strings.Contains(raw, "^") || strings.Contains(raw, "\n") {
		t.Fatalf("BAT continuations were not joined: %q", raw)
	}
}

func TestUpdateStrategiesDownloadsReportsAndReloads(t *testing.T) {
	body := testBatch
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/contents/":
			_ = json.NewEncoder(w).Encode([]githubContent{{
				Name: "general (TEST).bat", DownloadURL: "http://" + r.Host + "/general-test.bat",
			}})
		case "/general-test.bat":
			_, _ = w.Write([]byte(body))
		case "/bin/tls_test.bin":
			_, _ = w.Write([]byte("test-payload"))
		case "/.service/version.txt":
			_, _ = w.Write([]byte("test-version\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	oldIndex, oldRaw := strategyIndexURL, strategyRawBaseURL
	strategyIndexURL, strategyRawBaseURL = server.URL+"/contents/", server.URL+"/"
	defer func() {
		strategyIndexURL, strategyRawBaseURL = oldIndex, oldRaw
		ReloadStrategies()
	}()

	dir := t.TempDir() + "/catalog"
	t.Setenv("ZAPRETIFY_STRATEGIES_DIR", dir)
	ReloadStrategies()
	summary, err := UpdateStrategies(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Added) != 1 || len(summary.AssetsAdded) != 1 || !summary.Changed() {
		t.Fatalf("unexpected first update: %#v", summary)
	}
	strategies, err := Strategies()
	if err != nil {
		t.Fatal(err)
	}
	if len(strategies) != 2 {
		t.Fatalf("downloaded catalog has %d strategies, want working plus one upstream profile", len(strategies))
	}
	if _, err := FindStrategy("general (TEST)"); err != nil {
		t.Fatal(err)
	}
	assets, err := extractAssets()
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(assets)
	if data, err := os.ReadFile(filepath.Join(assets, "tls_test.bin")); err != nil || string(data) != "test-payload" {
		t.Fatalf("downloaded payload is unavailable: %q %v", data, err)
	}

	second, err := UpdateStrategies(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if second.Changed() || second.String() != "изменений нет" {
		t.Fatalf("unchanged catalog was reported incorrectly: %#v", second)
	}

	body = strings.Replace(testBatch, "--dpi-desync=fake --dpi-desync-fake-tls", "--dpi-desync=fake --dpi-desync-repeats=7 --dpi-desync-fake-tls", 1)
	third, err := UpdateStrategies(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(third.Updated) != 1 || !strings.Contains(third.String(), "~1") {
		t.Fatalf("changed strategy was not reported: %#v (%s)", third, third.String())
	}
}

func TestUpdateStrategiesRejectsInvalidCatalog(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/contents/":
			_ = json.NewEncoder(w).Encode([]githubContent{{Name: "general (BAD).bat", DownloadURL: "http://" + r.Host + "/bad.bat"}})
		case "/bad.bat":
			_, _ = w.Write([]byte("@echo off\nstart \"x\" \"%BIN%winws.exe\" --filter-udp=443\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	oldIndex, oldRaw := strategyIndexURL, strategyRawBaseURL
	strategyIndexURL, strategyRawBaseURL = server.URL+"/contents/", server.URL+"/"
	defer func() {
		strategyIndexURL, strategyRawBaseURL = oldIndex, oldRaw
		ReloadStrategies()
	}()
	dir := t.TempDir() + "/catalog"
	t.Setenv("ZAPRETIFY_STRATEGIES_DIR", dir)
	ReloadStrategies()
	if _, err := UpdateStrategies(context.Background(), dir); err == nil {
		t.Fatal("invalid BAT was accepted")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("invalid update created a catalog: %v", err)
	}
}
