package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/tg-fnos-dl/tg-fnos-dl/internal/config"
)

func TestParseSubscriptionUserInfo(t *testing.T) {
	upload, download, total, expire := parseSubscriptionUserInfo("upload=1; download=2; total=100; expire=200")
	if upload != 1 || download != 2 || total != 100 || expire != 200 {
		t.Fatalf("unexpected values: %d %d %d %d", upload, download, total, expire)
	}
	upload, download, total, expire = parseSubscriptionUserInfo("bad; total=bad; expire=9")
	if upload != 0 || download != 0 || total != 0 || expire != 9 {
		t.Fatalf("unexpected fallback: %d %d %d %d", upload, download, total, expire)
	}
}

func TestParseProxyNamesAndRegions(t *testing.T) {
	data := []byte(`proxies:
  - name: "Singapore AWS 01"
  - name: "Japan AWS 01"
  - name: "Taiwan HiNet 01"
  - name: "Hong Kong HK 01"
  - name: "United States US 01"
`)
	names, err := parseProxyNames(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 5 {
		t.Fatalf("got %d names", len(names))
	}
	regions := regionsForNodeNames(names)
	want := []string{"香港", "台湾", "日本", "新加坡", "美国"}
	if strings.Join(regions, ",") != strings.Join(want, ",") {
		t.Fatalf("regions = %v, want %v", regions, want)
	}
}

func TestValidateProxyNameAndURL(t *testing.T) {
	if _, err := validateProxyName("默认订阅"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", "a/b", "a\\b", "a·b"} {
		if _, err := validateProxyName(name); err == nil {
			t.Fatalf("name %q should be rejected", name)
		}
	}
	if _, err := validateProxyURL("https://example.com/sub?token=1"); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", "ftp://example.com/x", "https://example.com/a b", "https://example.com/\"x"} {
		if _, err := validateProxyURL(raw); err == nil {
			t.Fatalf("url %q should be rejected", raw)
		}
	}
}

func TestFetchSubscriptionLocked(t *testing.T) {
	body := []byte(`proxies:
  - name: "Singapore AWS 01"
  - name: "Japan AWS 01"
`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != proxySubscriptionUA {
			t.Fatalf("unexpected user agent %q", r.Header.Get("User-Agent"))
		}
		w.Header().Set("subscription-userinfo", "upload=10; download=20; total=1000; expire=1700000000")
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	dir := t.TempDir()
	s := &Server{cfg: config.Config{PkgVar: dir}, subscriptions: []proxySubscription{{ID: "demo", Name: "默认订阅", URL: srv.URL}}}
	if err := s.fetchSubscriptionLocked(context.Background(), 0); err != nil {
		t.Fatal(err)
	}
	sub := s.subscriptions[0]
	if sub.Upload != 10 || sub.Download != 20 || sub.Total != 1000 || sub.Expire != 1700000000 {
		t.Fatalf("unexpected userinfo: %+v", sub)
	}
	if sub.NodeCount != 2 {
		t.Fatalf("node count = %d", sub.NodeCount)
	}
	if strings.Join(sub.Regions, ",") != "日本,新加坡" {
		t.Fatalf("regions = %v", sub.Regions)
	}
	info, err := os.Stat(filepath.Join(dir, "mihomo", "providers", "sub_demo.yaml"))
	if err != nil || info.Size() == 0 {
		t.Fatalf("provider file missing: %v", err)
	}
}

func TestBuildClashConfigLocked(t *testing.T) {
	dir := t.TempDir()
	s := &Server{
		cfg: config.Config{PkgVar: dir},
		subscriptions: []proxySubscription{{
			ID: "a1", Name: "机场 A", Regions: []string{"香港", "日本", "新加坡"},
		}},
	}
	if err := os.MkdirAll(filepath.Join(dir, "mihomo", "providers"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mihomo", "providers", "sub_a1.yaml"), []byte("proxies: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	data, err := s.buildClashConfigLocked("secret-token")
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["external-controller"] != proxyControllerAddr || cfg["secret"] != "secret-token" || cfg["store-selected"] != true {
		t.Fatalf("controller config = %#v", cfg)
	}
	groups, _ := cfg["proxy-groups"].([]any)
	if len(groups) != 5 {
		t.Fatalf("group count = %d", len(groups))
	}
	top, _ := groups[len(groups)-1].(map[string]any)
	if top["name"] != proxySelectGroupName {
		t.Fatalf("top group = %#v", top)
	}
	proxies, _ := top["proxies"].([]any)
	if len(proxies) != 5 {
		t.Fatalf("top proxies = %#v", proxies)
	}
	if proxies[0] != "机场 A · 自动选择" || proxies[len(proxies)-1] != "DIRECT" {
		t.Fatalf("top proxies = %#v", proxies)
	}
	providers, _ := cfg["proxy-providers"].(map[string]any)
	provider, _ := providers["sub_a1"].(map[string]any)
	if provider["type"] != "file" || provider["path"] != "./providers/sub_a1.yaml" {
		t.Fatalf("provider = %#v", provider)
	}
}

func TestBuildClashConfigDirectFallback(t *testing.T) {
	s := &Server{cfg: config.Config{PkgVar: t.TempDir()}}
	data, err := s.buildClashConfigLocked("s")
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	groups, _ := cfg["proxy-groups"].([]any)
	if len(groups) != 1 {
		t.Fatalf("groups = %#v", groups)
	}
	top, _ := groups[0].(map[string]any)
	proxies, _ := top["proxies"].([]any)
	if len(proxies) != 1 || proxies[0] != "DIRECT" {
		t.Fatalf("top = %#v", top)
	}
}
