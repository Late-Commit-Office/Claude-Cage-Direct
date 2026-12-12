package managedproxy

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

func enableDirect(t *testing.T) {
	t.Helper()
	previous := directNodeEnabled
	directNodeEnabled = true
	t.Cleanup(func() { directNodeEnabled = previous })
}

func TestDirectNodeIsBuiltInButNeverSaved(t *testing.T) {
	enableDirect(t)
	profile := t.TempDir()
	s, err := Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Sources) != 1 || s.Sources[0].ID != DirectSourceID {
		t.Fatalf("new store sources = %+v, want only the built-in direct source", s.Sources)
	}
	if n, ok := s.Find(DirectNodeID); !ok || n.Type != "direct" {
		t.Fatalf("direct node missing: %+v", n)
	}
	if err = s.Import("local", "", []byte("proxies:\n  - {name: a, type: socks5, server: 203.0.113.1, port: 1080}\n"), "", 0, ""); err != nil {
		t.Fatal(err)
	}
	s.Selected = DirectNodeID
	if err = s.Save(profile); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(Dir(profile), "sources.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(`"id": "`+DirectSourceID+`"`)) || bytes.Contains(b, []byte(`"type": "direct"`)) {
		t.Fatalf("built-in direct source was written to disk:\n%s", b)
	}
	loaded, err := Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Sources) != 2 || loaded.Sources[0].ID != DirectSourceID || loaded.Sources[1].Name != "local" {
		t.Fatalf("reloaded sources = %+v", loaded.Sources)
	}
	if loaded.Selected != DirectNodeID {
		t.Fatalf("selected = %q, want the direct node", loaded.Selected)
	}
}

func TestDirectNodeRuntimeUsesDirectOutbound(t *testing.T) {
	enableDirect(t)
	s, err := parseStore(nil, true)
	if err != nil {
		t.Fatal(err)
	}
	s.Selected = DirectNodeID
	route, err := s.Route()
	if err != nil || !slices.Equal(route, []string{DirectNodeID}) {
		t.Fatalf("route = %v, %v", route, err)
	}
	if blocked := s.BlockedNodes(); blocked[DirectNodeID] != "" {
		t.Fatalf("direct node blocked: %s", blocked[DirectNodeID])
	}
	data, err := s.runtimeWithSocket(filepath.Join(t.TempDir(), "core.sock"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		Proxies []map[string]any `yaml:"proxies"`
		Groups  []struct {
			Name    string   `yaml:"name"`
			Proxies []string `yaml:"proxies"`
		} `yaml:"proxy-groups"`
		Rules []string `yaml:"rules"`
	}
	if err = yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range config.Proxies {
		if p["name"] == DirectNodeID {
			found = p["type"] == "direct" && p["ip-version"] == "ipv4" && p["dialer-proxy"] == nil && p["server"] == nil
		}
	}
	if !found {
		t.Fatalf("direct outbound missing or changed: %v", config.Proxies)
	}
	if len(config.Groups) != 1 || config.Groups[0].Name != Group || !slices.Equal(config.Groups[0].Proxies, []string{DirectNodeID}) {
		t.Fatalf("groups = %+v", config.Groups)
	}
	if last := config.Rules[len(config.Rules)-1]; last != "MATCH,REJECT" {
		t.Fatalf("last rule = %q, want MATCH,REJECT", last)
	}
	bound, err := BindInterface(data, "en0")
	if err != nil || !bytes.Contains(bound, []byte("interface-name: en0")) {
		t.Fatalf("interface binding failed: %v\n%s", err, bound)
	}
}

// Re-importing into the built-in source is not refused (a hook there kept
// conflicting with upstream), but the result is never saved: the built-in
// source is back on the next load.
func TestDirectSourceReimportIsNotSaved(t *testing.T) {
	enableDirect(t)
	profile := t.TempDir()
	s, err := Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Import("x", "", []byte("proxies:\n  - {name: a, type: socks5, server: 203.0.113.1, port: 1080}\n"), DirectSourceID, 0, ""); err != nil {
		t.Fatal(err)
	}
	if err = s.Save(profile); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(Dir(profile), "sources.json"))
	if err != nil || bytes.Contains(raw, []byte(DirectSourceID)) {
		t.Fatalf("built-in source written to disk: %v\n%s", err, raw)
	}
	s, err = Load(profile)
	if err != nil || len(s.Sources) != 1 || s.Sources[0].ID != DirectSourceID || len(s.Sources[0].Nodes) != 1 || s.Sources[0].Nodes[0].ID != DirectNodeID {
		t.Fatalf("built-in source not restored: %v %+v", err, s.Sources)
	}
}

// A profile saved in direct mode must still open in the official build,
// which has no direct node: it loads, finds no valid exit and stays offline.
func TestDirectProfileOpensWithoutDirectNode(t *testing.T) {
	enableDirect(t)
	profile := t.TempDir()
	s, _ := Load(profile)
	s.Selected = DirectNodeID
	if err := s.Save(profile); err != nil {
		t.Fatal(err)
	}
	directNodeEnabled = false
	official, err := Load(profile)
	if err != nil {
		t.Fatalf("official build cannot read the profile: %v", err)
	}
	if len(official.Sources) != 0 {
		t.Fatalf("official build sees sources %+v", official.Sources)
	}
	if _, err := official.Route(); err == nil {
		t.Fatal("official build accepted a route to the missing direct node")
	}
}

// The gate watcher reads the store through StoreReader, which parses it
// without Load; it must find the direct exit too, or the cage goes offline.
func TestDirectNodeVisibleToStoreReader(t *testing.T) {
	enableDirect(t)
	profile := t.TempDir()
	var r StoreReader
	fresh, err := r.Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := fresh.Find(DirectNodeID); !ok {
		t.Fatalf("missing store: direct node not found in %+v", fresh.Sources)
	}
	s, _ := Load(profile)
	s.Selected = DirectNodeID
	if err := s.Save(profile); err != nil {
		t.Fatal(err)
	}
	saved, err := r.Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := saved.Find(saved.Selected); !ok {
		t.Fatalf("saved store: selected direct node not found in %+v", saved.Sources)
	}
}
