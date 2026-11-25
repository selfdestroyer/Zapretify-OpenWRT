package lists

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureCreatesEightListsAndTelegramDefault(t *testing.T) {
	dir := t.TempDir()
	if err := Ensure(dir); err != nil {
		t.Fatal(err)
	}
	for _, tab := range Tabs {
		if _, err := os.Stat(filepath.Join(dir, tab.Filename)); err != nil {
			t.Fatalf("%s: %v", tab.Filename, err)
		}
	}
	entries, err := Entries(dir, "list-general-user.txt")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0] != "pclead.co.uk" {
		t.Fatalf("unexpected default user sites: %#v", entries)
	}
	if Mode(dir) != ModeNone {
		t.Fatalf("default IPSet mode is %s", Mode(dir))
	}
}

func TestEnsureMigratesOnlyFactoryPlaceholder(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "list-general-user.txt")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("domain.example.abc\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(dir); err != nil {
		t.Fatal(err)
	}
	entries, _ := Entries(dir, "list-general-user.txt")
	if len(entries) != 1 || entries[0] != "pclead.co.uk" {
		t.Fatalf("placeholder was not migrated: %#v", entries)
	}
	if err := os.WriteFile(path, []byte("my.example.org\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := Ensure(dir); err != nil {
		t.Fatal(err)
	}
	entries, _ = Entries(dir, "list-general-user.txt")
	if len(entries) != 1 || entries[0] != "my.example.org" {
		t.Fatalf("user entries were changed: %#v", entries)
	}
}

func TestAddNormalizesAndDeduplicates(t *testing.T) {
	dir := t.TempDir()
	if err := Add(dir, "list-general-user.txt", "https://Example.org/path?q=1"); err != nil {
		t.Fatal(err)
	}
	if err := Add(dir, "list-general-user.txt", "example.org"); err == nil {
		t.Fatal("duplicate must be rejected")
	}
	if err := Add(dir, "ipset-exclude-user.txt", "192.0.2.0/24"); err != nil {
		t.Fatal(err)
	}
	if err := Add(dir, "list-general.txt", "not-allowed.example"); err == nil {
		t.Fatal("upstream list must be read-only")
	}
}

func useTestUpstream(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	oldURLs := UpstreamURLs
	UpstreamURLs = map[string]string{}
	for name := range oldURLs {
		UpstreamURLs[name] = server.URL + "/" + name
	}
	t.Cleanup(func() { UpstreamURLs = oldURLs })
}

func TestUpdatePreservesUserListsAndMode(t *testing.T) {
	useTestUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ipsetBackupName) {
			_, _ = w.Write([]byte("192.0.2.0/24\n198.51.100.0/24\n"))
			return
		}
		_, _ = w.Write([]byte("updated.example\n"))
	})
	dir := t.TempDir()
	if err := Ensure(dir); err != nil {
		t.Fatal(err)
	}
	summary, err := Update(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Updated) != 4 || len(summary.Added) != 1 || summary.EntriesAdded == 0 {
		t.Fatalf("unexpected update summary: %#v", summary)
	}
	if err := SetMode(dir, ModeLoaded); err != nil {
		t.Fatal(err)
	}
	entries, _ := Entries(dir, "list-general-user.txt")
	if len(entries) != 1 || entries[0] != "pclead.co.uk" {
		t.Fatalf("user list changed during update: %#v", entries)
	}
	ipEntries, _ := Entries(dir, "ipset-all.txt")
	if len(ipEntries) != 2 {
		t.Fatalf("loaded IPSet has %d entries, want 2", len(ipEntries))
	}

	second, err := Update(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if second.Changed() || len(second.Unchanged) != 5 || !strings.Contains(second.String(), "изменений нет") {
		t.Fatalf("unchanged update was reported incorrectly: %#v (%s)", second, second.String())
	}
}

func TestUpdateAlwaysDownloadsIPSet(t *testing.T) {
	ipsetRequests := 0
	useTestUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ipsetBackupName) {
			ipsetRequests++
			_, _ = w.Write([]byte("192.0.2.0/24\n"))
			return
		}
		_, _ = w.Write([]byte("updated.example\n"))
	})
	dir := t.TempDir()
	summary, err := Update(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if ipsetRequests != 1 || len(summary.Updated)+len(summary.Added) != 5 || Mode(dir) != ModeNone {
		t.Fatalf("IPSet was not downloaded in disabled mode: requests=%d summary=%#v", ipsetRequests, summary)
	}
	if _, err := Update(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	if ipsetRequests != 2 {
		t.Fatalf("IPSet was not checked on the next update: requests=%d", ipsetRequests)
	}
}

func TestUpdateReportsAddedAndRemovedEntries(t *testing.T) {
	body := "one.example\n"
	useTestUpstream(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ipsetBackupName) {
			_, _ = w.Write([]byte("192.0.2.0/24\n"))
			return
		}
		_, _ = w.Write([]byte(body))
	})
	dir := t.TempDir()
	if _, err := Update(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	body = "one.example\ntwo.example\n"
	summary, err := Update(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if summary.EntriesAdded != 4 || summary.EntriesRemoved != 0 {
		t.Fatalf("unexpected entry diff: %#v", summary)
	}
	if !strings.Contains(summary.String(), "+4") {
		t.Fatalf("entry diff is missing from message: %s", summary.String())
	}
}
