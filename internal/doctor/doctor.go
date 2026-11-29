package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ongyoo/gokub/internal/catalog"
	"github.com/ongyoo/gokub/internal/goversion"
	"github.com/ongyoo/gokub/internal/manifest"
	"github.com/ongyoo/gokub/internal/projectgraph"
	"github.com/ongyoo/gokub/internal/projectupgrade"
)

// Result is one doctor check. A Warning passes (it never fails the run) but
// flags something the user should fix, such as manifest drift.
type Result struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Warning bool   `json:"warning,omitempty"`
	Info    string `json:"info"`
}

type Report struct {
	OK       bool     `json:"ok"`
	Total    int      `json:"total"`
	Passed   int      `json:"passed"`
	Failed   int      `json:"failed"`
	Warnings int      `json:"warnings"`
	Checks   []Result `json:"checks"`
}

func Analyze(root string) Report {
	checks := Check(root)
	report := Report{OK: true, Total: len(checks), Checks: checks}
	for _, check := range checks {
		if check.OK {
			report.Passed++
			if check.Warning {
				report.Warnings++
			}
		} else {
			report.Failed++
			report.OK = false
		}
	}
	return report
}

func Check(root string) []Result {
	checks := []Result{}
	requiredDirs := []string{"cmd", "internal", "pkg", "config", "docs", "tests"}
	preview, _ := manifest.Read(filepath.Join(root, manifest.FileName))
	if preview.Template == "existing" {
		requiredDirs = nil
	}
	for _, dir := range requiredDirs {
		checks = append(checks, exists(filepath.Join(root, dir), "directory "+dir))
	}
	checks = append(checks, exists(filepath.Join(root, manifest.FileName), "manifest"))
	m, err := manifest.Read(filepath.Join(root, manifest.FileName))
	if err != nil {
		checks = append(checks, Result{Name: "manifest readable", OK: false, Info: err.Error()})
	} else {
		checks = append(checks, Result{Name: "manifest readable", OK: true, Info: "ok"})
		if err := manifest.Validate(m); err != nil {
			checks = append(checks, Result{Name: "manifest valid", OK: false, Info: err.Error()})
		} else {
			checks = append(checks, Result{Name: "manifest valid", OK: true, Info: "ok"})
		}
		checks = append(checks, fileContains(filepath.Join(root, "go.mod"), "module "+m.Module, "module path"))
		checks = append(checks, exists(filepath.Join(root, "gokub.init"), "GOKUB initialization marker"))
		if m.GoVersion == "" {
			checks = append(checks, Result{Name: "Go version policy", OK: true, Info: "not recorded in manifest; run gokub upgrade"})
		} else {
			checks = append(checks, fileContains(filepath.Join(root, "go.mod"), "go "+m.GoVersion, "Go version"))
			checks = append(checks, Result{Name: "Go version policy", OK: true, Info: "Go " + m.GoVersion + ": " + goversion.Description(m.GoVersion)})
			if content, readErr := os.ReadFile(filepath.Join(root, "go.mod")); readErr == nil {
				if version := goversion.EffectiveGoMod(string(content)); goversion.BelowSecurityFloor(version) {
					// Advisory like the rest of the version policy: legacy projects
					// are guided to upgrade, not failed.
					checks = append(checks, Result{Name: "Go security floor", OK: true, Warning: true, Info: goversion.FloorGuidance(version)})
				}
			}
		}
		if m.Template != "existing" {
			checks = append(checks, exists(filepath.Join(root, "cmd", m.Name+"-service", "main.go"), "service entrypoint"))
			checks = append(checks, exists(filepath.Join(root, ".env.example"), "environment example"))
		}
		switch m.Agents {
		case "all", "":
			checks = append(checks, exists(filepath.Join(root, ".codex", "config.toml"), "Codex MCP config"))
			checks = append(checks, exists(filepath.Join(root, ".mcp.json"), "MCP client config"))
		case "codex":
			checks = append(checks, exists(filepath.Join(root, ".codex", "config.toml"), "Codex MCP config"))
		case "claude":
			checks = append(checks, exists(filepath.Join(root, ".mcp.json"), "MCP client config"))
		}
		if graph, graphErr := projectgraph.Build(root, false); graphErr != nil {
			checks = append(checks, Result{Name: "architecture boundaries", OK: false, Info: graphErr.Error()})
		} else if analysis := projectgraph.Analyze(graph); !analysis.OK {
			checks = append(checks, Result{Name: "architecture boundaries", OK: false, Info: fmt.Sprintf("%d violation(s); run gokub graph --check", len(analysis.Violations))})
		} else {
			checks = append(checks, Result{Name: "architecture boundaries", OK: true, Info: "ok"})
		}
		checks = append(checks, upToDateResult(m))
		checks = append(checks, driftResult(root, m))
		checks = append(checks, contractResult(root, m.Module))
		for _, feature := range m.Features {
			base := strings.SplitN(feature, ":", 2)[0]
			if !catalog.HasFeature(base) {
				checks = append(checks, Result{Name: "feature " + feature, OK: false, Info: "unknown feature in manifest"})
			}
		}
	}
	return checks
}

// upToDateResult mirrors the manifest findings of gokub upgrade --check (schema
// and stale feature entries) so doctor and upgrade never disagree.
func upToDateResult(m manifest.Manifest) Result {
	var issues []string
	if m.SchemaVersion < manifest.CurrentSchemaVersion {
		issues = append(issues, fmt.Sprintf("schema %d is older than %d", m.SchemaVersion, manifest.CurrentSchemaVersion))
	}
	if stale := projectupgrade.DeprecatedFeatures(m.Features); len(stale) > 0 {
		issues = append(issues, "deprecated feature entries (now database/messaging): "+strings.Join(stale, ", "))
	}
	if len(issues) == 0 {
		return Result{Name: "manifest up to date", OK: true, Info: "ok"}
	}
	return Result{Name: "manifest up to date", OK: true, Warning: true,
		Info: strings.Join(issues, "; ") + "; run gokub upgrade --check, then gokub upgrade (backs up .gokub.yaml)"}
}

func fileContains(path, expected, name string) Result {
	content, err := os.ReadFile(path)
	if err != nil {
		return Result{Name: name, OK: false, Info: err.Error()}
	}
	if !strings.Contains(string(content), expected) {
		return Result{Name: name, OK: false, Info: fmt.Sprintf("%s does not contain %q", path, expected)}
	}
	return Result{Name: name, OK: true, Info: "ok"}
}

func exists(path, name string) Result {
	if _, err := os.Stat(path); err != nil {
		return Result{Name: name, OK: false, Info: fmt.Sprintf("missing %s", path)}
	}
	return Result{Name: name, OK: true, Info: "ok"}
}
