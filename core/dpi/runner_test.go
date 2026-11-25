package dpi

import (
	"strings"
	"testing"
)

func TestEngineArgsUseFlowsealFakeTLSAutoAlt3(t *testing.T) {
	args := strings.Join(engineArgs(Config{Queue: 200, HostlistPath: "/tmp/zapretify-hosts.txt"}), " ")
	for _, want := range []string{
		"--qnum=200",
		"--dpi-desync-fwmark=0x40000000",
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

func TestNFTScriptIsNarrowAndLoopSafe(t *testing.T) {
	script := nftScript(200, []string{"104.21.80.254", "172.67.155.165"})
	for _, want := range []string{
		"add table inet zapretify",
		"add element inet zapretify cf4 { 104.21.80.254, 172.67.155.165 }",
		"hook postrouting priority 99",
		"meta mark and 0x40000000 == 0",
		"ip daddr @cf4 tcp dport 443",
		"queue num 200 bypass",
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("nft script does not contain %q:\n%s", want, script)
		}
	}
	if strings.Contains(script, "hook forward") {
		t.Fatal("the first Cloudflare-only iteration must not intercept all LAN forwarding")
	}
}
