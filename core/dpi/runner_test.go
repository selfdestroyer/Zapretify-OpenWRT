package dpi

import (
	"strings"
	"testing"
)

func TestEngineArgsPreserveProviderProvenStrategy(t *testing.T) {
	strategy, err := FindStrategy(DefaultStrategyID)
	if err != nil {
		t.Fatal(err)
	}
	argsList, err := engineArgs(Config{Queue: 200, HostlistPath: "/tmp/zapretify-hosts.txt", ListsDir: "/tmp/zapretify-lists"}, strategy, "")
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(argsList, " ")
	for _, want := range []string{
		"--qnum=200",
		"--dpi-desync-fwmark=0x40000000",
		"--filter-tcp=443",
		"--hostlist=/tmp/zapretify-hosts.txt",
		"--hostlist=/tmp/zapretify-lists/list-general-user.txt",
		"--hostlist=/tmp/zapretify-lists/list-google.txt",
		"--ipset=/tmp/zapretify-lists/ipset-all.txt",
		"--dpi-desync=fake",
		"--dpi-desync-repeats=6",
		"--dpi-desync-fake-tls-mod=rnd,dupsid,sni=www.google.com",
		"--dpi-desync-fooling=ts",
	} {
		if !strings.Contains(args, want) {
			t.Fatalf("engine arguments do not contain %q: %s", want, args)
		}
	}
	if strings.Contains(args, "hostfakesplit") {
		t.Fatalf("the working provider-specific strategy must not contain hostfakesplit: %s", args)
	}
}

func TestNFTScriptCoversRouterAndLANWithoutLoops(t *testing.T) {
	script := nftScript(200)
	for _, want := range []string{
		"add table inet zapretify",
		"hook postrouting priority 99",
		"hook forward priority 99",
		"meta mark and 0x40000000 == 0",
		"tcp dport 443 ct original packets 1-9",
		"queue num 200 bypass",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("nft script does not contain %q:\n%s", want, script)
		}
	}
	if strings.Count(script, "queue num 200 bypass") != 2 {
		t.Fatalf("expected separate router and LAN queue rules:\n%s", script)
	}
}
