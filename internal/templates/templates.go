package templates

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/ongyoo/gokub/internal/manifest"
)

var excluded = map[string]bool{
	".git": true, ".gocache": true, ".idea": true, "node_modules": true,
	"dist": true, "tmp": true, ".env": true, ".DS_Store": true,
	".gokub-template.json": true, ".gokub.yaml": true, "gokub.init": true,
}

// Scaffold turns an existing project into a reusable template: it copies the
// tree, rewriting the project's module path to {{module}} and its
// cmd/<name>-service directory to cmd/{{project_name}}-service, and dropping
// .gokub.yaml/.env/.git. It returns the detected module and project name.
func Scaffold(from, out string) (module, name string, err error) {
	module = moduleFromGoMod(from)
	if module == "" {
		return "", "", fmt.Errorf("no go.mod module found in %s; run this from a Go project root or pass --from", from)
	}
	name = projectName(from)
	replacements := map[string]string{module: "{{module}}"}
	if name != "" {
		// Only the service directory carries the name in a functional path; a
		// broad name replacement would over-match, so keep it to that token.
		replacements[name+"-service"] = "{{project_name}}-service"
	}
	if err := copyTree(from, out, replacements); err != nil {
		_ = os.RemoveAll(out)
		return "", "", err
	}
	// Capture the project's conventions so `gokub new --template` reproduces the
	// same stack (framework, database, …) and later `gokub add crud` follows it.
	if meta, ok := detectMeta(from); ok {
		if data, err := json.MarshalIndent(meta, "", "  "); err == nil {
			_ = os.WriteFile(filepath.Join(out, metaFileName), data, 0o644)
		}
	}
	return module, name, nil
}

const metaFileName = ".gokub-template.json"

// TemplateMeta records a template's conventions, read at `gokub new` time.
type TemplateMeta struct {
	Framework    string `json:"framework,omitempty"`
	Database     string `json:"database,omitempty"`
	Messaging    string `json:"messaging,omitempty"`
	Style        string `json:"style,omitempty"`
	Architecture string `json:"architecture,omitempty"`
	HandlerStyle string `json:"handler_style,omitempty"`
}

func metaFromManifest(m manifest.Manifest) TemplateMeta {
	return TemplateMeta{
		Framework: m.Framework, Database: m.Database, Messaging: m.Messaging,
		Style: m.Style, Architecture: m.Architecture, HandlerStyle: m.HandlerStyle,
	}
}

// detectMeta reads a GOKUB project's manifest directly (exact), or falls back to
// a light detection from a plain Go project's go.mod.
func detectMeta(from string) (TemplateMeta, bool) {
	if m, err := manifest.Read(filepath.Join(from, manifest.FileName)); err == nil {
		return metaFromManifest(m), true
	}
	data, err := os.ReadFile(filepath.Join(from, "go.mod"))
	if err != nil {
		return TemplateMeta{}, false
	}
	gomod := string(data)
	meta := TemplateMeta{Framework: detectFrameworkFromGoMod(gomod), Database: detectDatabaseFromGoMod(gomod)}
	if meta.Framework == "" && meta.Database == "" {
		return TemplateMeta{}, false
	}
	return meta, true
}

func detectFrameworkFromGoMod(gomod string) string {
	switch {
	case strings.Contains(gomod, "gofiber/fiber/v2"):
		return "fiber-v2"
	case strings.Contains(gomod, "gofiber/fiber"):
		return "fiber"
	case strings.Contains(gomod, "labstack/echo"):
		return "echo"
	case strings.Contains(gomod, "gin-gonic/gin"):
		return "gin"
	}
	return ""
}

func detectDatabaseFromGoMod(gomod string) string {
	switch {
	case strings.Contains(gomod, "jackc/pgx"):
		return "pgx"
	case strings.Contains(gomod, "mongo-driver"):
		return "mongodb"
	case strings.Contains(gomod, "gorm.io"):
		return "postgres"
	}
	return ""
}

// Metadata returns a resolved template's conventions, if it recorded any.
func Conventions(source string) (TemplateMeta, bool) {
	data, err := os.ReadFile(filepath.Join(source, metaFileName))
	if err != nil {
		return TemplateMeta{}, false
	}
	var meta TemplateMeta
	if json.Unmarshal(data, &meta) != nil {
		return TemplateMeta{}, false
	}
	return meta, true
}

func moduleFromGoMod(dir string) string {
	content, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, "module "); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

func projectName(dir string) string {
	if m, err := manifest.Read(filepath.Join(dir, manifest.FileName)); err == nil && m.Name != "" {
		return m.Name
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Base(filepath.Clean(dir))
}

func Add(name, source string) (string, error) {
	info, err := os.Stat(source)
	if err != nil {
		return "", fmt.Errorf("read template source: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("template source must be a directory")
	}
	if name == "" {
		name = filepath.Base(filepath.Clean(source))
	}
	if err := validateName(name); err != nil {
		return "", err
	}
	destination, err := storedPath(name)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(destination); err == nil {
		return "", fmt.Errorf("template %q already exists; remove it before replacing", name)
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if err := copyTree(source, destination, nil); err != nil {
		_ = os.RemoveAll(destination)
		return "", err
	}
	// copyTree excludes the metadata file (so it never lands in generated
	// projects); preserve it in the stored template when present.
	if data, err := os.ReadFile(filepath.Join(source, metaFileName)); err == nil {
		_ = os.WriteFile(filepath.Join(destination, metaFileName), data, 0o644)
	}
	return name, nil
}

func Remove(name string) error {
	if err := validateName(name); err != nil {
		return err
	}
	path, err := storedPath(name)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("template %q is not installed", name)
	}
	return os.RemoveAll(path)
}

func Names() ([]string, error) {
	root, err := rootDir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func Resolve(nameOrPath string) (string, bool, error) {
	if info, err := os.Stat(nameOrPath); err == nil && info.IsDir() {
		absolute, err := filepath.Abs(nameOrPath)
		return absolute, true, err
	}
	if err := validateName(nameOrPath); err != nil {
		return "", false, nil
	}
	path, err := storedPath(nameOrPath)
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return path, info.IsDir(), nil
}

func Generate(source, root string, m manifest.Manifest) error {
	target := filepath.Join(root, m.Name)
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("target %s already exists", target)
	} else if !os.IsNotExist(err) {
		return err
	}
	replacements := map[string]string{
		"{{project_name}}": m.Name,
		"{{module}}":       m.Module,
		"{{go_version}}":   m.GoVersion,
		"{{template}}":     m.Template,
		"{{style}}":        m.Style,
		"{{framework}}":    m.Framework,
		"{{database}}":     m.Database,
		"{{architecture}}": m.Architecture,
		"{{messaging}}":    m.Messaging,
	}
	if err := copyTree(source, target, replacements); err != nil {
		_ = os.RemoveAll(target)
		return err
	}
	return manifest.Write(filepath.Join(target, manifest.FileName), m)
}

func copyTree(source, destination string, replacements map[string]string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == source {
			return os.MkdirAll(destination, 0o755)
		}
		excludeEnv := strings.HasPrefix(entry.Name(), ".env") && entry.Name() != ".env.example"
		if excluded[entry.Name()] || excludeEnv {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		relative, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		relative = replace(relative, replacements)
		target := filepath.Join(destination, relative)
		if entry.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if replacements != nil && isText(content) {
			content = []byte(replace(string(content), replacements))
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, content, info.Mode().Perm())
	})
}

func replace(value string, replacements map[string]string) string {
	for placeholder, replacement := range replacements {
		value = strings.ReplaceAll(value, placeholder, replacement)
	}
	return value
}

func isText(content []byte) bool {
	for _, value := range content {
		if value == 0 {
			return false
		}
	}
	return true
}

func rootDir() (string, error) {
	data, err := dataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(data, "templates"), nil
}

func Purge() error {
	data, err := dataDir()
	if err != nil {
		return err
	}
	return os.RemoveAll(data)
}

func dataDir() (string, error) {
	if value := os.Getenv("GOKUB_HOME"); value != "" {
		return value, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".gokub"), nil
}

func storedPath(name string) (string, error) {
	root, err := rootDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, name), nil
}

func validateName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\\`) {
		return fmt.Errorf("template name %q must be a single directory-safe name", name)
	}
	return nil
}
