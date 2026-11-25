package dpi

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCatalogHasAllDesktopStrategies(t *testing.T) {
	strategies, err := Strategies()
	if err != nil {
		t.Fatal(err)
	}
	if len(strategies) != 23 {
		t.Fatalf("got %d strategies including the working profile, want 23", len(strategies))
	}
	if strategies[0].ID != DefaultStrategyID {
		t.Fatalf("first strategy is %q, want %q", strategies[0].ID, DefaultStrategyID)
	}
}

func TestEveryCatalogStrategyBuildsAllTCPProfiles(t *testing.T) {
	strategies, err := Strategies()
	if err != nil {
		t.Fatal(err)
	}
	assetPattern := regexp.MustCompile(`%BIN%([A-Za-z0-9_.-]+)`)
	available, err := extractAssets()
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(available)

	for _, strategy := range strategies {
		t.Run(strategy.ID, func(t *testing.T) {
			args, err := strategyArgs(strategy, "/tmp/zapretify-hosts.txt", "/tmp/zapretify-lists", available)
			if err != nil {
				t.Fatal(err)
			}
			joined := strings.Join(args, " ")
			for _, want := range []string{
				"--hostlist=/tmp/zapretify-hosts.txt",
				"--hostlist=/tmp/zapretify-lists/list-general.txt",
				"--hostlist=/tmp/zapretify-lists/list-general-user.txt",
				"--hostlist=/tmp/zapretify-lists/list-google.txt",
				"--ipset=/tmp/zapretify-lists/ipset-all.txt",
			} {
				if !strings.Contains(joined, want) {
					t.Fatalf("missing %q in %s", want, joined)
				}
			}
			if strings.Contains(joined, "%BIN%") || strings.Contains(joined, "ACTIVE_DISCORD") || strings.Contains(joined, "ACTIVE_GAME") {
				t.Fatalf("strategy contains an unresolved or UDP-only profile: %s", joined)
			}
			if strings.Count(joined, "--new") != 3 {
				t.Fatalf("expected general, Google and IPSet profiles: %s", joined)
			}
			for _, match := range assetPattern.FindAllStringSubmatch(strategy.RawArgs, -1) {
				name := match[1]
				if !strings.Contains(joined, name) {
					continue
				}
				if _, err := os.Stat(filepath.Join(available, name)); err != nil {
					t.Fatalf("required embedded payload %s: %v", name, err)
				}
			}
		})
	}
}

func TestCaretAndQuotedArguments(t *testing.T) {
	args, err := splitArgs(unescapeCaret(`--dpi-desync-fake-tls=^! --dpi-desync-split-pos=1 --fake="a b" --literal="^!"`))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--dpi-desync-fake-tls=!", "--dpi-desync-split-pos=1", "--fake=a b", "--literal=^!"}
	if len(args) != len(want) {
		t.Fatalf("got %#v, want %#v", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("argument %d is %q, want %q", i, args[i], want[i])
		}
	}
}

func TestUnknownStrategyIsRejected(t *testing.T) {
	if _, err := FindStrategy("does-not-exist"); err == nil {
		t.Fatal("unknown strategy must return an error")
	}
}
