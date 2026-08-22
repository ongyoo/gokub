package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// mcpClients maps a client key to a human label and its config kind.
var mcpClients = []struct {
	key   string
	label string
}{
	{"claude-desktop", "Claude Desktop"},
	{"claude-code", "Claude Code"},
	{"codex", "Codex"},
	{"cursor", "Cursor"},
}

// gokubExecutable returns the absolute path to the running gokub binary so GUI
// clients that do not inherit the shell PATH can still launch it. It falls back
// to the bare command name.
func gokubExecutable() string {
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			return resolved
		}
		return exe
	}
	return "gokub"
}

// mcpConfigPath returns the config file path and format ("json" or "toml") for a
// client, or an error for an unknown client.
func mcpConfigPath(client string) (path, format string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	switch client {
	case "claude-desktop":
		if runtime.GOOS == "darwin" {
			return filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json"), "json", nil
		}
		return filepath.Join(home, ".config", "Claude", "claude_desktop_config.json"), "json", nil
	case "claude-code":
		return filepath.Join(home, ".claude.json"), "json", nil
	case "cursor":
		return filepath.Join(home, ".cursor", "mcp.json"), "json", nil
	case "codex":
		return filepath.Join(home, ".codex", "config.toml"), "toml", nil
	default:
		return "", "", fmt.Errorf("unknown client %q (want claude-desktop, claude-code, codex, or cursor)", client)
	}
}

// installMCPClient registers the gokub MCP server in the client's config,
// merging into any existing configuration idempotently. It returns the path
// written.
func installMCPClient(client, command string) (string, error) {
	path, format, err := mcpConfigPath(client)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if format == "toml" {
		return path, installCodexTOML(path, command)
	}
	return path, installMCPJSON(path, command)
}

// installMCPJSON merges { mcpServers: { gokub: {command,args} } } into a JSON
// config, preserving every other key.
func installMCPJSON(path, command string) error {
	root := map[string]any{}
	if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
		if err := json.Unmarshal(data, &root); err != nil {
			return fmt.Errorf("existing config %s is not valid JSON: %w", path, err)
		}
	}
	servers, _ := root["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	servers["gokub"] = map[string]any{
		"command": command,
		"args":    []string{"mcp", "serve"},
	}
	root["mcpServers"] = servers
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

// installCodexTOML appends the [mcp_servers.gokub] block to Codex's TOML config
// when it is not already present.
func installCodexTOML(path, command string) error {
	existing := ""
	if data, err := os.ReadFile(path); err == nil {
		existing = string(data)
	}
	if strings.Contains(existing, "[mcp_servers.gokub]") {
		return nil
	}
	block := fmt.Sprintf("\n[mcp_servers.gokub]\ncommand = %q\nargs = [\"mcp\", \"serve\"]\n", command)
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		block = "\n" + block
	}
	return os.WriteFile(path, []byte(existing+block), 0o644)
}

// printMCPInstructions prints per-client copy-paste setup when no --client is
// given, so nothing is modified without an explicit target.
func printMCPInstructions(out io.Writer, command string) {
	p := newPalette()
	fmt.Fprintf(out, "%s\n", p.silver("Link the GOKUB MCP server to your AI client:"))
	fmt.Fprintf(out, "  %s\n", p.dim("auto-install (writes the client config):"))
	for _, c := range mcpClients {
		fmt.Fprintf(out, "    %s  %s\n", p.amber("gokub mcp install --client "+c.key), p.dim(c.label))
	}
	fmt.Fprintf(out, "\n  %s\n", p.dim("Claude Code CLI (project or user scope):"))
	fmt.Fprintf(out, "    %s\n", p.amber("claude mcp add gokub -- "+command+" mcp serve"))
	fmt.Fprintf(out, "\n  %s\n", p.dim("manual JSON (Claude Desktop / Cursor mcpServers):"))
	fmt.Fprintf(out, "    %s\n", p.silver(`"gokub": { "command": "`+command+`", "args": ["mcp", "serve"] }`))
}
