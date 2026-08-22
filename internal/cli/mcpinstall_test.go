package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallMCPJSONMergePreservesConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(path, []byte(`{"keep":true,"mcpServers":{"other":{"command":"x"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := installMCPJSON(path, "/usr/local/bin/gokub"); err != nil {
		t.Fatal(err)
	}
	// Idempotent: a second run must not duplicate or corrupt anything.
	if err := installMCPJSON(path, "/usr/local/bin/gokub"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		t.Fatalf("output not valid JSON: %v", err)
	}
	if root["keep"] != true {
		t.Error("dropped unrelated top-level key")
	}
	servers, _ := root["mcpServers"].(map[string]any)
	if _, ok := servers["other"]; !ok {
		t.Error("dropped unrelated server")
	}
	gokub, ok := servers["gokub"].(map[string]any)
	if !ok || gokub["command"] != "/usr/local/bin/gokub" {
		t.Errorf("gokub server not registered: %v", servers["gokub"])
	}
}

func TestInstallCodexTOMLIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[other]\nx = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := installCodexTOML(path, "/usr/local/bin/gokub"); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	got := string(data)
	if n := strings.Count(got, "[mcp_servers.gokub]"); n != 1 {
		t.Fatalf("expected exactly one gokub block, got %d:\n%s", n, got)
	}
	if !strings.Contains(got, "[other]") {
		t.Error("dropped existing TOML section")
	}
}

func TestMCPConfigPathUnknownClient(t *testing.T) {
	if _, _, err := mcpConfigPath("notaclient"); err == nil {
		t.Fatal("expected error for unknown client")
	}
}
