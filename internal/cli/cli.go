package cli

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	gokub "github.com/ongyoo/gokub"
	"github.com/ongyoo/gokub/internal/agentskills"
	"github.com/ongyoo/gokub/internal/catalog"
	"github.com/ongyoo/gokub/internal/completion"
	"github.com/ongyoo/gokub/internal/doctor"
	"github.com/ongyoo/gokub/internal/generator"
	"github.com/ongyoo/gokub/internal/goversion"
	"github.com/ongyoo/gokub/internal/manifest"
	"github.com/ongyoo/gokub/internal/mcpserver"
	"github.com/ongyoo/gokub/internal/modelgen"
	"github.com/ongyoo/gokub/internal/plugins"
	"github.com/ongyoo/gokub/internal/projectcontext"
	"github.com/ongyoo/gokub/internal/projectgraph"
	"github.com/ongyoo/gokub/internal/projectinit"
	"github.com/ongyoo/gokub/internal/projectstatus"
	"github.com/ongyoo/gokub/internal/projectupgrade"
	"github.com/ongyoo/gokub/internal/selfupdate"
	customtemplates "github.com/ongyoo/gokub/internal/templates"
)

func Run(args []string, in io.Reader, out, errOut io.Writer) error {
	if len(args) > 0 && args[0] == "mcp" {
		return runMCP(args[1:], in, out)
	}
	if bannerAllowed(args, out) {
		startupLogo(out, gokub.Version)
	}
	if len(args) == 0 {
		return runCommandCenter(in, out, errOut)
	}
	// `gokub <command> --help` shows that command's help instead of surfacing a
	// "flag: help requested" parse error from the subcommand flag set.
	if args[0] != "help" {
		for _, a := range args[1:] {
			if a == "-h" || a == "--help" || a == "help" {
				help([]string{args[0]}, out)
				return nil
			}
		}
	}
	switch args[0] {
	case "init":
		return runInit(args[1:], out)
	case "new":
		return runNew(args[1:], in, out)
	case "add":
		return runAdd(args[1:], in, out)
	case "remove":
		return runRemove(args[1:], out)
	case "enable":
		return runEnable(args[1:], in, out)
	case "disable":
		return runDisable(args[1:], out)
	case "switch":
		return runSwitch(args[1:], out)
	case "status":
		return runStatus(args[1:], out)
	case "context":
		return runContext(args[1:], out)
	case "doctor":
		return runDoctor(args[1:], out)
	case "score":
		return runScore(args[1:], out)
	case "graph":
		return runGraph(args[1:], out)
	case "upgrade":
		return runUpgrade(args[1:], in, out)
	case "update":
		return runUpdate(args[1:], in, out)
	case "recipe":
		return runRecipe(args[1:], out)
	case "ai":
		return runAI(args[1:], in, out)
	case "agent":
		return runAgent(args[1:], out)
	case "template":
		return runTemplate(args[1:], in, out)
	case "plugin":
		return runPlugin(args[1:], in, out, errOut)
	case "skill", "skills":
		return runSkill(args[1:], out)
	case "completion":
		return runCompletion(args[1:], out)
	case "uninstall":
		return runUninstall(args[1:], in, out)
	case "version":
		return runVersion(args[1:], out)
	case "--version", "-v":
		return runVersion(nil, out)
	case "help", "--help", "-h":
		help(args[1:], out)
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runCommandCenter(in io.Reader, out, errOut io.Writer) error {
	input, ok := in.(*os.File)
	if !ok || !terminalAvailable(input) {
		usage(out)
		return nil
	}
	palette := newPalette()
	for {
		_, projectErr := os.Stat(manifest.FileName)
		inProject := projectErr == nil
		actions := commandCenterActions(inProject)
		selected, ok := newPrompter(in, out, 1).menuChoice("Choose workflow", actions, actions[0])
		if !ok {
			// Input ended (EOF or closed terminal): leave the command center.
			return nil
		}
		exit, err := runCommandCenterAction(selected, in, out, errOut)
		if err != nil {
			fmt.Fprintf(out, "  %s %v\n", palette.fail("error:"), err)
		}
		if exit {
			return nil
		}
		fmt.Fprintln(out)
	}
}

// runCommandCenterAction runs one menu selection. It returns exit=true when the
// command center should stop: after a project is created or a feature is added,
// or when the user chooses Exit. Read-only actions return exit=false so the menu
// keeps looping and stays ready for the next command.
func runCommandCenterAction(selected string, in io.Reader, out, errOut io.Writer) (bool, error) {
	switch selected {
	case "Initialize existing project":
		return true, runInit(nil, out)
	case "New project":
		return true, runNew(nil, in, out)
	case "Add feature":
		options := append([]string{"custom module"}, catalog.FeatureNames()...)
		feature := newPrompter(in, out, 1).choice("Feature", options, "custom module")
		name := ""
		switch feature {
		case "custom module":
			feature = "crud"
			name = newPrompter(in, out, 1).ask("Module name", "product")
		case "crud":
			name = newPrompter(in, out, 1).ask("Resource name", "product")
		}
		args := []string{feature}
		if name != "" {
			args = append(args, name)
		}
		return true, runAdd(args, in, out)
	case "Generate model from JSON":
		return true, runAdd([]string{"model"}, in, out)
	case "Project status":
		return false, runStatus(nil, out)
	case "Doctor":
		return false, runDoctor(nil, out)
	case "Project score":
		return false, runScore(nil, out)
	case "Dependency graph":
		return false, runGraph(nil, out)
	case "Upgrade project":
		return false, runUpgrade(nil, in, out)
	case "Community templates":
		operation := newPrompter(in, out, 1).choice("Template workflow", []string{"Search and install", "List installed", "Add local folder"}, "Search and install")
		switch operation {
		case "Search and install":
			query := newPrompter(in, out, 1).ask("Search", "api")
			return false, runTemplate([]string{"search", query, "--install"}, in, out)
		case "Add local folder":
			path := newPrompter(in, out, 1).ask("Template folder", "./template")
			return false, runTemplate([]string{"add", path}, in, out)
		default:
			return false, runTemplate([]string{"list"}, in, out)
		}
	case "Plugins":
		return false, runPlugin([]string{"list"}, in, out, errOut)
	case "AI assistants":
		provider := newPrompter(in, out, 1).choice("Add assistant guidance", []string{"all", "codex", "claude", "copilot", "gemini", "portable"}, "all")
		return false, runAgent([]string{"init", "--provider", provider}, out)
	case "Agent skills":
		return false, runSkill([]string{"list"}, out)
	case "Update CLI":
		return false, runUpdate(nil, in, out)
	case "Install shell completion":
		return false, runCompletion([]string{"install"}, out)
	case "Help":
		help(nil, out)
		return false, nil
	case "Exit":
		return true, nil
	default:
		usage(out)
		return true, nil
	}
}

func commandCenterActions(inProject bool) []string {
	if !inProject {
		return []string{"Initialize existing project", "New project", "Community templates", "Plugins", "Install shell completion", "Update CLI", "Help", "Exit"}
	}
	return []string{
		"Add feature", "Generate model from JSON", "Project status", "Doctor",
		"Project score", "Dependency graph", "Upgrade project", "Community templates",
		"Plugins", "AI assistants", "Agent skills", "Install shell completion", "Update CLI", "New project", "Help", "Exit",
	}
}

func runInit(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	provider := fs.String("provider", "all", "agent provider")
	name := fs.String("name", "", "project name override")
	framework := fs.String("framework", "", "framework override")
	database := fs.String("database", "", "database override")
	messaging := fs.String("messaging", "", "messaging override")
	architecture := fs.String("architecture", "", "architecture override")
	style := fs.String("style", "", "project style override")
	force := fs.Bool("force", false, "refresh GOKUB-managed agent files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		return fmt.Errorf("usage: gokub init [path] [flags]")
	}
	root := "."
	if fs.NArg() == 1 {
		root = fs.Arg(0)
	}
	result, err := projectinit.Initialize(root, projectinit.Options{
		Provider: *provider, Name: *name, Framework: *framework, Database: *database,
		Messaging: *messaging, Architecture: *architecture, Style: *style, Force: *force,
	})
	if err != nil {
		return err
	}
	p := newPalette()
	if result.CreatedManifest {
		success(out, "initialized existing Go project %s", result.Manifest.Name)
	} else {
		success(out, "refreshed GOKUB agent context for %s", result.Manifest.Name)
	}
	fmt.Fprintf(out, "  %s %s\n", p.dim("module     "), p.silver(result.Manifest.Module))
	fmt.Fprintf(out, "  %s %s / %s / %s\n", p.dim("detected   "), p.silver(result.Manifest.Framework), p.silver(result.Manifest.Database), p.silver(result.Manifest.Messaging))
	fmt.Fprintf(out, "  %s %s\n", p.dim("marker     "), p.amber("gokub.init"))
	fmt.Fprintf(out, "  %s\n", p.dim("AI agents can now read the installed skills and use GOKUB MCP tools."))
	return nil
}

func runCompletion(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: gokub completion <bash|zsh|fish|install>")
	}
	if args[0] == "install" {
		if len(args) > 2 {
			return fmt.Errorf("usage: gokub completion install [bash|zsh|fish]")
		}
		shell := ""
		if len(args) == 2 {
			shell = args[1]
		}
		path, err := completion.Install(shell)
		if err != nil {
			return err
		}
		success(out, "installed shell completion at %s", path)
		fmt.Fprintln(out, newPalette().dim("Open a new terminal session to activate it."))
		return nil
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: gokub completion <bash|zsh|fish>")
	}
	script, err := completion.Script(args[0])
	if err != nil {
		return err
	}
	fmt.Fprint(out, script)
	return nil
}

func runSkill(args []string, out io.Writer) error {
	operation := "list"
	if len(args) > 0 {
		operation = args[0]
		args = args[1:]
	}
	if operation == "list" {
		if len(args) != 0 {
			return fmt.Errorf("usage: gokub skill list")
		}
		section(out, "Agent Skills")
		for _, name := range []string{"gokub-project", "gokub-add-domain", "gokub-verify-change"} {
			fmt.Fprintf(out, "  %s\n", name)
		}
		status := agentskills.Status(".")
		p := newPalette()
		for _, agent := range []string{"codex", "claude", "copilot", "gemini", "portable"} {
			state := p.dim("not installed")
			if status[agent] {
				state = p.ok("installed")
			}
			fmt.Fprintf(out, "  %-10s %s\n", agent, state)
		}
		return nil
	}
	fs := flag.NewFlagSet("skill "+operation, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	agent := fs.String("agent", "all", "agent target")
	force := fs.Bool("force", false, "replace existing skill files")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: gokub skill %s [--agent all|codex|claude|copilot|gemini|portable]", operation)
	}
	switch operation {
	case "install":
		written, err := agentskills.Install(".", *agent, *force)
		if err != nil {
			return err
		}
		if len(written) == 0 {
			fmt.Fprintln(out, newPalette().dim("Skills are already installed. Use --force to refresh them."))
			return nil
		}
		success(out, "installed GOKUB skill pack for %s", *agent)
		for _, path := range written {
			fmt.Fprintf(out, "  %s\n", newPalette().dim(path))
		}
		return nil
	case "remove":
		removed, err := agentskills.Remove(".", *agent)
		if err != nil {
			return err
		}
		if len(removed) == 0 {
			fmt.Fprintln(out, newPalette().dim("No installed skill files found."))
			return nil
		}
		success(out, "removed GOKUB skill pack for %s", *agent)
		return nil
	default:
		return fmt.Errorf("usage: gokub skill [list|install|remove]")
	}
}

func runUninstall(args []string, in io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	yes := fs.Bool("yes", false, "skip confirmation")
	purge := fs.Bool("purge", false, "remove custom templates and local GOKUB data")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: gokub uninstall [--yes] [--purge]")
	}
	if !*yes {
		prompt := newPrompter(in, out, 1)
		if prompt.choice("Uninstall GOKUB CLI?", []string{"No", "Yes"}, "No") != "Yes" {
			fmt.Fprintln(out, newPalette().dim("Uninstall cancelled."))
			return nil
		}
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate GOKUB executable: %w", err)
	}
	if homebrewExecutable(executable) {
		return fmt.Errorf("GOKUB is managed by Homebrew; run `brew uninstall gokub` so Homebrew can remove it cleanly")
	}
	if err := removeExecutable(executable); err != nil {
		return err
	}
	success(out, "removed %s", executable)
	if *purge {
		if err := customtemplates.Purge(); err != nil {
			return fmt.Errorf("CLI removed, but local data could not be purged: %w", err)
		}
		success(out, "removed local GOKUB templates and configuration")
	} else {
		fmt.Fprintln(out, newPalette().dim("Custom templates in ~/.gokub were kept. Use --purge to remove them."))
	}
	return nil
}

func homebrewExecutable(path string) bool {
	paths := []string{path}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		paths = append(paths, resolved)
	}
	for _, candidate := range paths {
		slashPath := filepath.ToSlash(candidate)
		if strings.Contains(slashPath, "/Cellar/gokub/") || strings.Contains(slashPath, "/linuxbrew/.linuxbrew/Cellar/gokub/") {
			return true
		}
	}
	return false
}

func removeExecutable(path string) error {
	base := strings.ToLower(filepath.Base(path))
	if base != "gokub" && base != "gokub.exe" {
		return fmt.Errorf("refusing to remove unexpected executable %q", path)
	}
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}

func runTemplate(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 || args[0] == "list" {
		names, err := customtemplates.Names()
		if err != nil {
			return err
		}
		section(out, "Custom Templates")
		if len(names) == 0 {
			fmt.Fprintln(out, newPalette().dim("  No custom templates installed."))
			return nil
		}
		for _, name := range names {
			commandLine(out, name, "installed")
		}
		return nil
	}
	switch args[0] {
	case "search":
		query := ""
		flagArgs := args[1:]
		if len(flagArgs) > 0 && !strings.HasPrefix(flagArgs[0], "-") {
			query = flagArgs[0]
			flagArgs = flagArgs[1:]
		}
		fs := flag.NewFlagSet("template search", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		limit := fs.Int("limit", 10, "maximum search results")
		install := fs.Bool("install", false, "choose and install a search result")
		if err := fs.Parse(flagArgs); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("usage: gokub template search [query] [--limit 10] [--install]")
		}
		results, err := customtemplates.Search(customtemplates.SearchOptions{
			Query: query, Limit: *limit, Token: os.Getenv("GITHUB_TOKEN"),
		})
		if err != nil {
			return err
		}
		section(out, "Community Templates")
		if len(results) == 0 {
			fmt.Fprintln(out, newPalette().dim("  No repositories with the gokub-template topic matched."))
			return nil
		}
		for _, result := range results {
			detail := result.Description
			if detail == "" {
				detail = "No description"
			}
			commandLine(out, result.Repository, fmt.Sprintf("%d stars  %s", result.Stars, detail))
		}
		if !*install {
			fmt.Fprintf(out, "\n  %s\n", newPalette().dim("Install: gokub template install <owner/repo>"))
			return nil
		}
		choices := make([]string, 0, len(results))
		for _, result := range results {
			choices = append(choices, result.Repository)
		}
		selected := newPrompter(in, out, 1).choice("Install template", choices, choices[0])
		installed, err := customtemplates.Install(customtemplates.InstallOptions{Repository: selected})
		if err != nil {
			return err
		}
		success(out, "installed community template %s", installed)
		return nil
	case "install":
		if len(args) < 2 || strings.HasPrefix(args[1], "-") {
			return fmt.Errorf("usage: gokub template install <owner/repo|GitHub URL> [--ref tag] [--subdir path] [--name name]")
		}
		fs := flag.NewFlagSet("template install", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		ref := fs.String("ref", "", "Git branch or tag")
		subdir := fs.String("subdir", "", "template directory inside the repository")
		name := fs.String("name", "", "installed template name")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("usage: gokub template install <owner/repo|GitHub URL> [--ref tag] [--subdir path] [--name name]")
		}
		installed, err := customtemplates.Install(customtemplates.InstallOptions{
			Repository: args[1], Ref: *ref, Subdir: *subdir, Name: *name,
		})
		if err != nil {
			return err
		}
		success(out, "installed community template %s", installed)
		return nil
	case "add":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("usage: gokub template add [name] <path>")
		}
		name, path := "", args[1]
		if len(args) == 3 {
			name, path = args[1], args[2]
		}
		installed, err := customtemplates.Add(name, path)
		if err != nil {
			return err
		}
		success(out, "installed template %s", installed)
		return nil
	case "create":
		if len(args) < 2 || strings.HasPrefix(args[1], "-") {
			return fmt.Errorf("usage: gokub template create <name> [--from <project-dir>]")
		}
		name := args[1]
		fs := flag.NewFlagSet("template create", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		from := fs.String("from", ".", "project directory to turn into a template")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		tmp, err := os.MkdirTemp("", "gokub-template-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		staged := filepath.Join(tmp, name)
		module, projectName, err := customtemplates.Scaffold(*from, staged)
		if err != nil {
			return err
		}
		installed, err := customtemplates.Add(name, staged)
		if err != nil {
			return err
		}
		p := newPalette()
		success(out, "created template %s from %s", installed, module)
		fmt.Fprintf(out, "  %s %s\n", p.dim("placeholders:"), p.silver("{{module}} (was "+module+"), {{project_name}} (was "+projectName+")"))
		fmt.Fprintf(out, "  %s %s\n", p.dim("use:"), p.silver("gokub new <name> --template "+installed+" --module github.com/you/<name>"))
		return nil
	case "remove":
		if len(args) != 2 {
			return fmt.Errorf("usage: gokub template remove <name>")
		}
		if err := customtemplates.Remove(args[1]); err != nil {
			return err
		}
		success(out, "removed template %s", args[1])
		return nil
	default:
		return fmt.Errorf("usage: gokub template [list|install|add|remove]")
	}
}

func runPlugin(args []string, in io.Reader, out, errOut io.Writer) error {
	if len(args) == 0 || args[0] == "list" {
		items, err := plugins.List()
		if err != nil {
			return err
		}
		section(out, "Plugins")
		if len(items) == 0 {
			fmt.Fprintln(out, newPalette().dim("  No plugins installed."))
			return nil
		}
		for _, item := range items {
			commandLine(out, item.Name+" "+item.Version, item.Description)
			for _, command := range item.Commands {
				fmt.Fprintf(out, "    %s %s\n", newPalette().amber(command.Name), newPalette().dim(command.Description))
			}
		}
		return nil
	}
	switch args[0] {
	case "create":
		if len(args) < 2 || strings.HasPrefix(args[1], "-") {
			return fmt.Errorf("usage: gokub plugin create <name> [--module module/path]")
		}
		fs := flag.NewFlagSet("plugin create", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		module := fs.String("module", "", "Go module path")
		if err := fs.Parse(args[2:]); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("usage: gokub plugin create <name> [--module module/path]")
		}
		path, err := plugins.Create(".", args[1], *module)
		if err != nil {
			return err
		}
		success(out, "created plugin scaffold %s", path)
		fmt.Fprintf(out, "  %s\n", newPalette().amber("cd "+path+" && make build && gokub plugin install ."))
		return nil
	case "install":
		if len(args) != 2 {
			return fmt.Errorf("usage: gokub plugin install <path>")
		}
		installed, err := plugins.Install(args[1])
		if err != nil {
			return err
		}
		success(out, "installed plugin %s %s", installed.Name, installed.Version)
		return nil
	case "pack":
		source := "."
		flagArgs := args[1:]
		if len(flagArgs) > 0 && !strings.HasPrefix(flagArgs[0], "-") {
			source = flagArgs[0]
			flagArgs = flagArgs[1:]
		}
		fs := flag.NewFlagSet("plugin pack", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		outputDir := fs.String("output", "", "artifact output directory")
		if err := fs.Parse(flagArgs); err != nil {
			return err
		}
		if fs.NArg() != 0 {
			return fmt.Errorf("usage: gokub plugin pack [path] [--output directory]")
		}
		artifact, err := plugins.Pack(source, *outputDir)
		if err != nil {
			return err
		}
		success(out, "packed plugin artifact")
		fmt.Fprintf(out, "  %s %s\n  %s %s\n  %s %s\n", newPalette().dim("archive "), artifact.Archive, newPalette().dim("checksum"), artifact.ChecksumFile, newPalette().dim("sha256  "), artifact.SHA256)
		return nil
	case "verify":
		if len(args) < 2 || len(args) > 3 {
			return fmt.Errorf("usage: gokub plugin verify <archive> [checksum-file]")
		}
		checksum := ""
		if len(args) == 3 {
			checksum = args[2]
		}
		artifact, err := plugins.Verify(args[1], checksum)
		if err != nil {
			return err
		}
		success(out, "verified plugin artifact %s", artifact.SHA256)
		return nil
	case "remove":
		if len(args) != 2 {
			return fmt.Errorf("usage: gokub plugin remove <name>")
		}
		if err := plugins.Remove(args[1]); err != nil {
			return err
		}
		success(out, "removed plugin %s", args[1])
		return nil
	case "run":
		if len(args) < 2 {
			return fmt.Errorf("usage: gokub plugin run <name> [command] [args...]")
		}
		return plugins.Execute(".", args[1], args[2:], in, out, errOut)
	default:
		return fmt.Errorf("usage: gokub plugin [list|create|install|pack|verify|run|remove]")
	}
}

func runMCP(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 1 && args[0] == "serve" {
		return mcpserver.Serve(".", in, out)
	}
	if len(args) >= 1 && args[0] == "install" {
		return runMCPInstall(args[1:], out)
	}
	return fmt.Errorf("usage: gokub mcp serve | gokub mcp install [--client claude-desktop|claude-code|codex|cursor]")
}

func runMCPInstall(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("mcp install", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	client := fs.String("client", "", "AI client: claude-desktop|claude-code|codex|cursor")
	if err := fs.Parse(args); err != nil {
		return err
	}
	command := gokubExecutable()
	if *client == "" {
		printMCPInstructions(out, command)
		return nil
	}
	path, err := installMCPClient(*client, command)
	if err != nil {
		return err
	}
	success(out, "linked GOKUB MCP to %s", *client)
	p := newPalette()
	fmt.Fprintf(out, "  %s %s\n", p.dim("config:"), p.silver(path))
	fmt.Fprintf(out, "  %s\n", p.dim("restart the client to load the gokub tools"))
	return nil
}

func runAgent(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" {
		help([]string{"agent"}, out)
		return nil
	}
	if args[0] != "init" {
		return fmt.Errorf("usage: gokub agent init [--provider codex|claude|copilot|gemini|portable|all]")
	}
	fs := flag.NewFlagSet("agent init", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	provider := fs.String("provider", "all", "agent provider")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	written, err := generator.WriteAgentFiles(".", *provider)
	if err != nil {
		return fmt.Errorf("run inside a GOKUB project: %w", err)
	}
	for _, file := range written {
		success(out, "wrote %s", file)
	}
	return nil
}

type versionInfo struct {
	CLI        string `json:"cli"`
	Version    string `json:"version"`
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
	BuildDate  string `json:"build_date"`
	GoVersion  string `json:"go_version"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
}

func runVersion(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonOutput := fs.Bool("json", false, "write machine-readable build metadata")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: gokub version [--json]")
	}
	info := versionInfo{
		CLI: "gokub", Version: gokub.Version, Repository: repository(),
		Commit: gokub.Commit, BuildDate: gokub.BuildDate, GoVersion: runtime.Version(),
		OS: runtime.GOOS, Arch: runtime.GOARCH,
	}
	if *jsonOutput {
		return json.NewEncoder(out).Encode(info)
	}
	p := newPalette()
	fmt.Fprintln(out, p.cyan("Version Details"))
	fmt.Fprintf(out, "  %s %s\n", p.dim("cli         "), p.silver(info.CLI))
	fmt.Fprintf(out, "  %s %s\n", p.dim("version     "), p.amber(info.Version))
	fmt.Fprintf(out, "  %s %s\n", p.dim("kit         "), p.silver("Go Project Kit"))
	fmt.Fprintf(out, "  %s %s\n", p.dim("commit      "), p.silver(info.Commit))
	fmt.Fprintf(out, "  %s %s\n", p.dim("built       "), p.silver(info.BuildDate))
	fmt.Fprintf(out, "  %s %s/%s %s\n", p.dim("runtime     "), p.silver(info.OS), p.silver(info.Arch), p.dim(info.GoVersion))
	fmt.Fprintf(out, "  %s %s\n", p.dim("update repo "), p.silver(info.Repository))
	fmt.Fprintf(out, "  %s %s\n", p.dim("update check"), p.amber("gokub update --check"))
	return nil
}

func runNew(args []string, in io.Reader, out io.Writer) error {
	positionalName := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		positionalName = args[0]
		args = args[1:]
	}
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	template := fs.String("template", "gin-clean", "project template")
	style := fs.String("style", "monolith", "project style")
	handlerStyle := fs.String("handler-style", "explicit", "handler style: explicit|result")
	framework := fs.String("framework", "gin", "web framework")
	database := fs.String("database", "postgres", "database")
	architecture := fs.String("architecture", "clean", "architecture")
	messaging := fs.String("messaging", "none", "messaging provider")
	agents := fs.String("agents", "all", "AI coding assistants: all|codex|claude|copilot|gemini|none")
	features := fs.String("features", "", "comma-separated add-ons: redis,auth,email,otel,cron,websocket,grpc,outbox,resilience")
	recipe := fs.String("recipe", "", "recipe to apply")
	module := fs.String("module", "", "Go module path")
	goVersion := fs.String("go-version", goversion.Recommended, "Go language version (major.minor)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	setFlags := visitedFlags(fs)
	wizard := positionalName == "" && fs.NArg() == 0
	prompts := newPrompter(in, out, newWizardTotal(wizard, fs.NArg(), positionalName, *module, setFlags))

	name := ""
	if positionalName != "" {
		name = positionalName
	} else if fs.NArg() > 0 {
		name = fs.Arg(0)
	} else {
		wizardHeader(out)
		name = prompts.ask("Project name", "example-api")
	}
	if wizard && *module == "" {
		*module = prompts.ask("Go module", "github.com/example/"+name)
	}
	if wizard && !setFlags["go-version"] {
		selection := prompts.choice("Go version", []string{
			goversion.Recommended + " (recommended)",
			"Custom",
		}, goversion.Recommended+" (recommended)")
		switch selection {
		case "Custom":
			*goVersion = promptStepReader(prompts.reader, out, 0, 0, "Go version (major.minor)", goversion.Recommended)
		default:
			*goVersion = strings.Fields(selection)[0]
		}
	}
	// Only ask about a template when the user has installed community templates;
	// otherwise the built-in kit generator is used and the question is noise.
	if wizard && !setFlags["template"] {
		if names, err := customtemplates.Names(); err == nil && len(names) > 0 {
			templateOptions := append([]string{"gin-clean", "fiber-clean"}, names...)
			*template = prompts.choice("Template", templateOptions, *template)
		}
	}
	if wizard && !setFlags["framework"] {
		*framework = prompts.choice("Framework", []string{"gin", "fiber", "fiber-v2", "echo"}, *framework)
	}
	if wizard && !setFlags["database"] {
		*database = prompts.choice("Database", []string{"postgres", "pgx", "mongodb", "none"}, *database)
	}
	if wizard && !setFlags["messaging"] {
		*messaging = prompts.choice("Messaging", []string{"none", "kafka", "rabbitmq", "nats"}, *messaging)
	}
	if wizard && !setFlags["handler-style"] {
		*handlerStyle = prompts.choice("Handler style", []string{"explicit", "result"}, *handlerStyle)
	}
	if wizard && !setFlags["features"] {
		*features = prompts.ask("Add-ons (comma-separated: redis,auth,email,otel,cron,websocket,grpc,outbox,resilience — or none)", "none")
	}
	if wizard && !setFlags["agents"] {
		*agents = prompts.choice("Vibe coding assistants", []string{"all", "codex", "claude", "copilot", "gemini", "none"}, *agents)
	}
	if wizard && !setFlags["recipe"] {
		*recipe = prompts.choice("Recipe", append([]string{"none"}, catalog.RecipeNames()...), "none")
		if *recipe == "none" {
			*recipe = ""
		}
	}
	if !wizard && setFlags["style"] && !setFlags["template"] {
		if *style == "microservices" {
			*template = "microservices"
		} else {
			*template = "monolith"
		}
	}
	m := manifest.New(name, *module)
	m.GoVersion = *goVersion
	m.Template = *template
	m.Style = *style
	m.HandlerStyle = *handlerStyle
	m.Framework = *framework
	m.Database = *database
	m.Architecture = *architecture
	m.Messaging = *messaging
	m.Agents = *agents
	// A community template can carry its own conventions (framework, database, …).
	// Apply them for any field the user did not set explicitly, so the new
	// project — and later `gokub add crud` — follow the template's stack.
	if source, custom, err := customtemplates.Resolve(m.Template); err == nil && custom {
		if meta, ok := customtemplates.Conventions(source); ok {
			applyTemplateConventions(&m, meta, setFlags)
		}
	}
	if err := validateProjectOptions(m); err != nil {
		return err
	}
	if support := goversion.Classify(m.GoVersion); support == goversion.Unsupported || support == goversion.Future {
		p := newPalette()
		fmt.Fprintf(out, "  %s Go %s: %s\n", p.amber("note:"), m.GoVersion, goversion.Description(m.GoVersion))
	}
	// The database and messaging live in their own manifest fields; do not also
	// record them as features. "pgx" in particular is not a catalog feature and
	// made doctor fail on every fresh project.
	for _, feature := range parseFeatureList(*features) {
		if !catalog.HasFeature(feature) {
			return fmt.Errorf("unknown add-on %q", feature)
		}
		manifest.AddFeature(&m, feature)
	}
	if wizard {
		renderProjectSummary(out, m, *recipe)
	}

	if *recipe != "" {
		r, ok := catalog.Recipes[*recipe]
		if !ok {
			return fmt.Errorf("unknown recipe %q", *recipe)
		}
		manifest.AddRecipe(&m, r.Name)
		for _, feature := range r.Features {
			manifest.RecordFeature(&m, feature, false)
		}
	}

	var genFile *os.File
	if f, ok := out.(*os.File); ok {
		genFile = f
	}
	spin := startSpinner(out, genFile, "generating project…")
	err := generator.NewProject(".", m)
	spin.Stop()
	if err != nil {
		return err
	}
	// Scaffold standalone add-ons (redis, auth, …); the kit generator already
	// wired database/messaging/CI. This also re-tidies for their new deps.
	if err := generator.ApplyAddOns(name, m.Features); err != nil {
		return fmt.Errorf("apply add-ons: %w", err)
	}
	success(out, "created %s", name)
	p := newPalette()
	// On an interactive terminal, step into the new project and open the command
	// center so the next action is one keypress away. (A child process cannot
	// change the parent shell's directory, so this applies within GOKUB only.)
	if inFile, ok := in.(*os.File); ok && terminalAvailable(inFile) {
		if err := os.Chdir(name); err == nil {
			fmt.Fprintf(out, "  %s %s\n", p.dim("entering project"), p.amber(name))
			fmt.Fprintf(out, "  %s\n", p.dim("run 'cd "+name+"' in your shell to stay here after exit"))
			return runCommandCenter(in, out, out)
		}
	}
	fmt.Fprintf(out, "  %s\n  %s\n", p.dim("next:"), p.amber("cd "+name+" && go test ./..."))
	return nil
}

// applyTemplateConventions fills manifest fields from a template's recorded
// conventions, skipping any the user set via a flag.
func applyTemplateConventions(m *manifest.Manifest, meta customtemplates.TemplateMeta, setFlags map[string]bool) {
	set := func(flag, value string, target *string) {
		if !setFlags[flag] && value != "" {
			*target = value
		}
	}
	set("framework", meta.Framework, &m.Framework)
	set("database", meta.Database, &m.Database)
	set("messaging", meta.Messaging, &m.Messaging)
	set("style", meta.Style, &m.Style)
	set("architecture", meta.Architecture, &m.Architecture)
	set("handler-style", meta.HandlerStyle, &m.HandlerStyle)
}

// parseFeatureList splits a comma-separated add-on list, ignoring blanks and
// "none".
func parseFeatureList(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "none") {
		return nil
	}
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" && !strings.EqualFold(p, "none") {
			out = append(out, strings.ToLower(p))
		}
	}
	return out
}

func validateProjectOptions(m manifest.Manifest) error {
	if err := manifest.Validate(m); err != nil {
		return err
	}
	allowed := map[string][]string{
		"style":        {"monolith", "microservices"},
		"framework":    {"gin", "fiber", "fiber-v2", "echo"},
		"database":     {"postgres", "pgx", "mongodb", "none"},
		"architecture": {"clean", "hexagonal", "layered"},
		"messaging":    {"none", "kafka", "rabbitmq", "nats"},
		"agents":       {"all", "codex", "claude", "copilot", "gemini", "none"},
	}
	values := map[string]string{
		"style": m.Style, "framework": m.Framework, "database": m.Database,
		"architecture": m.Architecture, "messaging": m.Messaging, "agents": m.Agents,
	}
	for field, options := range allowed {
		if !contains(options, values[field]) {
			return fmt.Errorf("unknown %s %q (choose: %s)", field, values[field], strings.Join(options, ", "))
		}
	}
	builtIn := contains([]string{"monolith", "microservices", "gin-clean", "fiber-clean", "worker", "grpc-service"}, m.Template)
	_, custom, err := customtemplates.Resolve(m.Template)
	if err != nil {
		return err
	}
	if !builtIn && !custom {
		return fmt.Errorf("unknown template %q; install it with gokub template add <path>", m.Template)
	}
	return nil
}

func runAdd(args []string, in io.Reader, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: gokub add <feature> [name]")
	}
	feature := args[0]
	if feature == "model" {
		return runAddModel(args[1:], in, out)
	}
	if feature == "endpoint" {
		return runAddEndpoint(args[1:], out)
	}
	// `custom` generates a named domain module (the CRUD five-file scaffold).
	if feature == "custom" {
		if len(args) < 2 {
			return fmt.Errorf("usage: gokub add custom <name>")
		}
		feature = "crud"
	}
	if !catalog.HasFeature(feature) {
		return fmt.Errorf("unknown feature %q", feature)
	}
	rest := args[1:]
	name := ""
	if len(rest) > 0 && !strings.HasPrefix(rest[0], "-") {
		name = rest[0]
		rest = rest[1:]
	}
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fieldsSpec := fs.String("fields", "", "domain fields: name:type[:validate],...")
	fromSQL := fs.String("from-sql", "", "path to a .sql file with a CREATE TABLE to derive fields from")
	sqlInline := fs.String("sql", "", "inline CREATE TABLE statement to derive fields from")
	authFlag := fs.Bool("auth", false, "protect the generated routes with RequireAuth (JWT bearer)")
	seedFlag := fs.Bool("seed", false, "generate a sample-data seeder and cmd/seed-<name> runner")
	if err := fs.Parse(rest); err != nil {
		return err
	}
	m, err := manifest.Read(manifest.FileName)
	if err != nil {
		return fmt.Errorf("run inside a GOKUB project: %w", err)
	}
	if feature == "crud" && (*fromSQL != "" || *sqlInline != "") {
		sqlText := *sqlInline
		if *fromSQL != "" {
			data, err := os.ReadFile(*fromSQL)
			if err != nil {
				return fmt.Errorf("read --from-sql file: %w", err)
			}
			sqlText = string(data)
		}
		resolved, err := generator.AddCRUDFromSQL(".", name, sqlText, *authFlag, *seedFlag)
		if err != nil {
			return err
		}
		name = resolved
	} else if feature == "crud" {
		if err := generator.AddCRUD(".", name, *fieldsSpec, *authFlag, *seedFlag); err != nil {
			return err
		}
	} else if err := generator.AddFeature(".", feature, name); err != nil {
		return err
	}
	record := feature
	if feature == "crud" && name != "" {
		record = "crud:" + name
	}
	manifest.RecordFeature(&m, record, true)
	if err := manifest.Write(manifest.FileName, m); err != nil {
		return err
	}
	if err := generator.TidyModule("."); err != nil {
		return fmt.Errorf("resolve dependencies: %w", err)
	}
	success(out, "added %s", record)
	if hint := featureHint(feature); hint != "" {
		fmt.Fprintf(out, "  %s\n", newPalette().dim(hint))
	}
	if feature == "crud" && name != "" {
		p := newPalette()
		wired, werr := generator.AutoWireDomain(".", name, *authFlag)
		if werr == nil && wired != "" {
			fmt.Fprintf(out, "  %s %s\n", p.dim("wired into"), p.silver(wired))
		} else {
			fmt.Fprintf(out, "  %s\n", p.dim("wire it into your server setup:"))
			for _, line := range strings.Split(generator.CRUDWiringSnippet(m.Module, name, m.Database, *authFlag), "\n") {
				fmt.Fprintf(out, "    %s\n", p.silver(line))
			}
		}
		if *seedFlag {
			fmt.Fprintf(out, "  %s\n", p.dim("seed sample data:"))
			fmt.Fprintf(out, "    %s\n", p.silver("go run ./cmd/seed-"+generator.FeatureName(name)+" -n 50"))
		}
	}
	return nil
}

func runAddEndpoint(args []string, out io.Writer) error {
	positional := []string{}
	for len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		positional = append(positional, args[0])
		args = args[1:]
	}
	if len(positional) < 2 {
		return fmt.Errorf("usage: gokub add endpoint <domain> <name> [--method POST] [--path /name]")
	}
	fs := flag.NewFlagSet("add endpoint", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	method := fs.String("method", "POST", "HTTP method: GET|POST|PUT|PATCH|DELETE")
	path := fs.String("path", "", "route path relative to the domain group (default /<name>)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	domain, name := positional[0], positional[1]
	if err := generator.AddEndpoint(".", domain, name, *method, *path); err != nil {
		return err
	}
	if err := generator.TidyModule("."); err != nil {
		return fmt.Errorf("resolve dependencies: %w", err)
	}
	p := newPalette()
	success(out, "added endpoint %s.%s", generator.FeatureName(domain), name)
	fmt.Fprintf(out, "  %s %s\n", p.dim("implement:"), p.silver("internal/"+generator.FeatureName(domain)+"/"+name+".go"))
	return nil
}

func runAddModel(args []string, in io.Reader, out io.Writer) error {
	name := ""
	flagArgs := args
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name = args[0]
		flagArgs = args[1:]
	}
	fs := flag.NewFlagSet("add model", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	input := fs.String("from", "", "JSON sample/JSON Schema path, or inline JSON")
	jsonText := fs.String("json", "", "inline JSON sample instead of a file")
	packageName := fs.String("package", "", "generated Go package name")
	output := fs.String("output", "", "generated Go file path")
	force := fs.Bool("force", false, "replace an existing generated model")
	if err := fs.Parse(flagArgs); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: gokub add model [name] [--from file.json|json] [--json '<text>'] [--package name] [--output path] [--force]")
	}
	if _, err := manifest.Read(manifest.FileName); err != nil {
		return fmt.Errorf("run inside a GOKUB project: %w", err)
	}
	prompts := newPrompter(in, out, 0)
	if *jsonText == "" && *input == "" {
		files, err := discoverJSONFiles(".")
		if err != nil {
			return err
		}
		options := append([]string{"paste JSON text"}, files...)
		selection := prompts.choice("JSON source", options, options[0])
		if selection == "paste JSON text" {
			*jsonText = prompts.ask("JSON", `{"id":1,"name":"Ada"}`)
		} else {
			*input = selection
		}
	}

	// Accept inline JSON from --json, from --from, or from an interactive paste.
	var content []byte
	source := *input
	switch {
	case *jsonText != "":
		content = []byte(*jsonText)
		source = "inline JSON"
	case looksLikeJSON(*input):
		content = []byte(*input)
		source = "inline JSON"
	}

	if name == "" {
		defaultName := modelNameFromPath(*input)
		if defaultName == "" {
			defaultName = "model"
		}
		name = prompts.ask("Model name", defaultName)
	}
	path, err := modelgen.Generate(modelgen.Options{
		Root: ".", Name: name, Package: *packageName, Input: *input, Content: content, Output: *output, Force: *force,
	})
	if err != nil {
		return err
	}
	success(out, "generated %s from %s", path, source)
	return nil
}

// looksLikeJSON reports whether s is inline JSON rather than a file path.
func looksLikeJSON(s string) bool {
	t := strings.TrimSpace(s)
	return strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")
}

func discoverJSONFiles(root string) ([]string, error) {
	files := []string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if path != root && (strings.HasPrefix(entry.Name(), ".") || contains([]string{"vendor", "node_modules", "dist"}, entry.Name())) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".json") {
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			files = append(files, filepath.ToSlash(relative))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("find JSON files: %w", err)
	}
	sort.SliceStable(files, func(i, j int) bool {
		iSchema := strings.HasSuffix(strings.ToLower(files[i]), ".schema.json")
		jSchema := strings.HasSuffix(strings.ToLower(files[j]), ".schema.json")
		if iSchema != jSchema {
			return iSchema
		}
		return files[i] < files[j]
	})
	return files, nil
}

func modelNameFromPath(path string) string {
	name := filepath.Base(path)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	name = strings.TrimSuffix(name, ".schema")
	if name == "" {
		return "model"
	}
	return name
}

func runRemove(args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: gokub remove <feature>")
	}
	m, err := manifest.Read(manifest.FileName)
	if err != nil {
		return fmt.Errorf("run inside a GOKUB project: %w", err)
	}
	manifest.RemoveFeature(&m, args[0])
	if m.Database == args[0] {
		m.Database = "none"
	}
	if m.Messaging == args[0] {
		m.Messaging = "none"
	}
	if err := manifest.Write(manifest.FileName, m); err != nil {
		return err
	}
	success(out, "removed %s from manifest", args[0])
	return nil
}

func runEnable(args []string, in io.Reader, out io.Writer) error {
	args, dryRun := takeFlag(args, "dry-run")
	args, manifestOnly := takeFlag(args, "manifest-only")
	if len(args) == 0 {
		return fmt.Errorf("usage: gokub enable <capability> [provider] [--dry-run] [--manifest-only]")
	}
	capabilityName := args[0]
	capability, ok := catalog.Capabilities[capabilityName]
	if !ok {
		return fmt.Errorf("unknown capability %q", capabilityName)
	}
	provider := ""
	if len(args) > 1 {
		provider = args[1]
		if !catalog.ProviderForCapability(capabilityName, provider) {
			return fmt.Errorf("%q is not a provider for capability %q", provider, capabilityName)
		}
	} else {
		prompts := newPrompter(in, out, 1)
		provider = prompts.choice("Provider for "+capabilityName, capability.Providers, capability.Providers[0])
	}
	return runProjectChange(out, dryRun, capabilityChange(capabilityName, provider, false, manifestOnly))
}

func runSwitch(args []string, out io.Writer) error {
	args, dryRun := takeFlag(args, "dry-run")
	args, manifestOnly := takeFlag(args, "manifest-only")
	if len(args) < 2 {
		return fmt.Errorf("usage: gokub switch <capability> <provider> [--dry-run] [--manifest-only]")
	}
	capabilityName := args[0]
	provider := args[1]
	if !catalog.ProviderForCapability(capabilityName, provider) {
		return fmt.Errorf("%q is not a provider for capability %q", provider, capabilityName)
	}
	return runProjectChange(out, dryRun, capabilityChange(capabilityName, provider, true, manifestOnly))
}

func runDisable(args []string, out io.Writer) error {
	args, dryRun := takeFlag(args, "dry-run")
	if len(args) == 0 {
		return fmt.Errorf("usage: gokub disable <capability> [provider] [--dry-run]")
	}
	capabilityName := args[0]
	capability, ok := catalog.Capabilities[capabilityName]
	if !ok {
		return fmt.Errorf("unknown capability %q", capabilityName)
	}
	remove := capability.Providers
	if len(args) > 1 {
		provider := args[1]
		if !catalog.ProviderForCapability(capabilityName, provider) {
			return fmt.Errorf("%q is not a provider for capability %q", provider, capabilityName)
		}
		remove = []string{provider}
	}
	all := len(args) == 1
	return runProjectChange(out, dryRun, projectChange{
		title: "disabled " + capabilityName,
		apply: func(root string, _ bool) error {
			path := filepath.Join(root, manifest.FileName)
			m, err := manifest.Read(path)
			if err != nil {
				return fmt.Errorf("run inside a GOKUB project: %w", err)
			}
			manifest.RemoveFeatures(&m, remove)
			switch capabilityName {
			case "messaging":
				if all || contains(remove, m.Messaging) {
					m.Messaging = "none"
					generator.UnwireMessaging(root)
				}
			case "database":
				if all || contains(remove, m.Database) {
					m.Database = "none"
				}
			}
			return manifest.Write(path, m)
		},
	})
}

func runContext(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("context", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonOutput := fs.Bool("json", false, "write the machine-readable project map")
	showRoutes := fs.Bool("routes", false, "list every route found in source")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, err := projectcontext.Build(".")
	if err != nil {
		return fmt.Errorf("run inside a GOKUB project: %w", err)
	}
	if *jsonOutput {
		return json.NewEncoder(out).Encode(ctx)
	}
	p := newPalette()
	fmt.Fprintf(out, "%s  %s\n", p.silver(ctx.Name), p.dim(ctx.Module))
	stack := ctx.Framework + " · " + ctx.Database + " · " + ctx.HandlerStyle
	if ctx.Messaging != "" {
		stack += " · " + ctx.Messaging
	}
	fmt.Fprintf(out, "%s\n", p.amber(stack))
	if len(ctx.Domains) == 0 {
		fmt.Fprintf(out, "%s\n", p.dim("no domains yet — scaffold one with 'gokub add crud <name> --fields \"...\"'"))
	} else {
		fmt.Fprintf(out, "%s\n", p.dim("domains:"))
		for _, d := range ctx.Domains {
			route := d.Route
			switch {
			case d.Unmounted:
				route = "(routes not mounted)"
			case route == "":
				route = "(no routes)"
			}
			fields := "[fields not derivable]"
			if len(d.Fields) > 0 {
				fields = "[" + strings.Join(d.Fields, ", ") + "]"
			}
			fmt.Fprintf(out, "  %-20s %-24s %s\n", p.silver(d.Path), p.dim(route), p.dim(fields))
		}
	}
	if len(ctx.Packages) > 0 {
		fmt.Fprintf(out, "%s\n", p.dim(fmt.Sprintf("packages (%d):", len(ctx.Packages))))
		for _, pkg := range ctx.Packages {
			fmt.Fprintf(out, "  %-28s %s\n", p.silver(pkg.Path), p.dim(pkg.Doc))
		}
	}
	partial := 0
	for _, r := range ctx.Routes {
		if r.Partial {
			partial++
		}
	}
	summary := fmt.Sprintf("routes: %d found in source", len(ctx.Routes))
	if partial > 0 {
		summary += fmt.Sprintf(", %d with an untraced group prefix", partial)
	}
	fmt.Fprintf(out, "%s\n", p.dim(summary+"; list them with --routes, or --json for file:line"))
	if *showRoutes {
		for _, r := range ctx.Routes {
			mark := ""
			if r.Partial {
				mark = " (prefix unknown)"
			}
			fmt.Fprintf(out, "  %-7s %-32s %s\n", r.Method, r.Path+mark, p.dim(fmt.Sprintf("%s:%d", r.File, r.Line)))
		}
	}
	return nil
}

func runStatus(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonOutput := fs.Bool("json", false, "write machine-readable project status")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: gokub status [--json]")
	}
	report, err := projectstatus.Build(".")
	if err != nil {
		return fmt.Errorf("run inside a GOKUB project: %w", err)
	}
	if *jsonOutput {
		return json.NewEncoder(out).Encode(report)
	}
	p := newPalette()
	section(out, "Project")
	fmt.Fprintf(out, "  %s %s\n", p.dim("name        "), p.silver(report.Project.Name))
	fmt.Fprintf(out, "  %s %s\n", p.dim("module      "), p.silver(report.Project.Module))
	fmt.Fprintf(out, "  %s %s\n", p.dim("template    "), p.amber(report.Project.Template))
	fmt.Fprintf(out, "  %s %s\n", p.dim("style       "), p.silver(report.Project.Style))
	fmt.Fprintf(out, "  %s %s %s\n", p.dim("go          "), p.amber(report.Project.GoVersion), p.dim(report.Project.GoSupport))
	fmt.Fprintf(out, "  %s %s\n", p.dim("architecture"), p.silver(report.Project.Architecture))
	fmt.Fprintf(out, "  %s %d\n", p.dim("schema      "), report.SchemaVersion)
	fmt.Fprintf(out, "  %s %s\n", p.dim("generator   "), p.silver(report.GeneratorVersion))
	fmt.Fprintf(out, "  %s %s\n", p.dim("go guidance "), p.dim(report.Project.GoGuidance))
	fmt.Fprintln(out)
	section(out, "Capabilities")
	for _, capability := range report.Capabilities {
		if !capability.Enabled {
			fmt.Fprintf(out, "  [%s] %-16s %s\n", p.dim("off"), capability.Name, p.dim(strings.Join(capability.AvailableProviders, ", ")))
			continue
		}
		fmt.Fprintf(out, "  [%s] %-16s %s\n", p.ok("on"), capability.Name, p.amber(strings.Join(capability.Providers, ", ")))
	}
	if len(report.Recipes) > 0 {
		fmt.Fprintln(out)
		section(out, "Recipes")
		for _, recipe := range report.Recipes {
			fmt.Fprintf(out, "  %s\n", p.silver(recipe))
		}
	}
	return nil
}

// featureHint is the next step printed after generating a feature that the
// user must wire by hand.
func featureHint(feature string) string {
	if feature == "resilience" {
		return "next: wire readiness, rate limit, shedding, and breakers in main; the snippet is in pkg/resilience/doc.go"
	}
	return ""
}

// capabilityChange enables (or, with replace, switches to) a capability
// provider. manifestOnly records the provider without generating files, for a
// project that already wired the library by hand (e.g. its own pkg/redisx).
func capabilityChange(capabilityName, provider string, replace, manifestOnly bool) projectChange {
	action := "enabled"
	if replace {
		action = "switched"
	}
	title := fmt.Sprintf("%s %s with %s", action, capabilityName, provider)
	if manifestOnly {
		title += " (manifest only)"
	}
	next := ""
	if !manifestOnly {
		next = featureHint(provider)
	}
	return projectChange{
		title: title,
		next:  next,
		tidy:  capabilityName == "messaging" && !manifestOnly,
		apply: func(root string, tidy bool) error {
			return applyCapabilityProvider(root, capabilityName, provider, replace, manifestOnly, tidy)
		},
	}
}

func applyCapabilityProvider(root, capabilityName, provider string, replace, manifestOnly, tidy bool) error {
	m, err := manifest.Read(filepath.Join(root, manifest.FileName))
	if err != nil {
		return fmt.Errorf("run inside a GOKUB project: %w", err)
	}
	capability := catalog.Capabilities[capabilityName]
	if replace {
		manifest.RemoveFeatures(&m, capability.Providers)
	}
	if !manifestOnly {
		if err := generator.AddFeature(root, provider, ""); err != nil {
			return err
		}
	}
	manifest.RecordFeature(&m, provider, true)
	if err := manifest.Write(filepath.Join(root, manifest.FileName), m); err != nil {
		return err
	}
	if tidy {
		if err := generator.TidyModule(root); err != nil {
			return fmt.Errorf("resolve dependencies: %w", err)
		}
	}
	return nil
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func runRecipe(args []string, out io.Writer) error {
	args, dryRun := takeFlag(args, "dry-run")
	if len(args) == 0 || args[0] == "list" {
		section(out, "Recipes")
		for _, name := range catalog.RecipeNames() {
			recipe := catalog.Recipes[name]
			commandLine(out, recipe.Name, recipe.Description)
		}
		return nil
	}
	if args[0] != "add" || len(args) < 2 {
		return fmt.Errorf("usage: gokub recipe add <name> [--dry-run]")
	}
	recipe, ok := catalog.Recipes[args[1]]
	if !ok {
		return fmt.Errorf("unknown recipe %q", args[1])
	}
	return runProjectChange(out, dryRun, projectChange{
		title: "applied recipe " + recipe.Name,
		tidy:  true,
		apply: func(root string, tidy bool) error {
			path := filepath.Join(root, manifest.FileName)
			m, err := manifest.Read(path)
			if err != nil {
				return fmt.Errorf("run inside a GOKUB project: %w", err)
			}
			for _, feature := range recipe.Features {
				if err := generator.AddFeature(root, feature, ""); err != nil {
					return err
				}
				manifest.RecordFeature(&m, feature, true)
			}
			manifest.AddRecipe(&m, recipe.Name)
			if err := manifest.Write(path, m); err != nil {
				return err
			}
			if tidy {
				if err := generator.TidyModule(root); err != nil {
					return fmt.Errorf("resolve dependencies: %w", err)
				}
			}
			return nil
		},
	})
}

func runDoctor(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonOutput := fs.Bool("json", false, "write a machine-readable report")
	strict := fs.Bool("strict", false, "fail on warnings too (manifest drift, stale entries); use in CI")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: gokub doctor [--json] [--strict]")
	}
	report := doctor.Analyze(".")
	result := func() error {
		if !report.OK {
			return fmt.Errorf("%d checks failed", report.Failed)
		}
		if *strict && report.Warnings > 0 {
			return fmt.Errorf("%d warning(s) with --strict", report.Warnings)
		}
		return nil
	}
	if *jsonOutput {
		content, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, string(content))
		return result()
	}
	p := newPalette()
	section(out, "Doctor")
	for _, result := range report.Checks {
		state := p.ok("ok")
		switch {
		case !result.OK:
			state = p.fail("fail")
		case result.Warning:
			state = p.amber("warn")
		}
		fmt.Fprintf(out, "  [%s] %-24s %s\n", state, result.Name, p.dim(result.Info))
	}
	if report.Warnings > 0 {
		fmt.Fprintf(out, "\n  %s\n", p.amber(fmt.Sprintf("%d warning(s): not failures, but GOKUB tools (status, context, AI rules) read this project wrong until fixed", report.Warnings)))
	}
	return result()
}

func runScore(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("score", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	jsonOutput := fs.Bool("json", false, "write machine-readable JSON")
	failUnder := fs.Int("fail-under", 0, "fail when the score is below this value")
	withTests := fs.Bool("with-tests", false, "also run go test ./... and fail when tests fail")
	integration := fs.Bool("integration", false, "with --with-tests, run with -tags integration")
	testTimeout := fs.Duration("test-timeout", 10*time.Minute, "time limit for --with-tests")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: gokub score [--json] [--fail-under 0-100] [--with-tests [--integration]]")
	}
	if *failUnder < 0 || *failUnder > 100 {
		return fmt.Errorf("--fail-under must be between 0 and 100")
	}
	report := doctor.Score(".")
	if *withTests || *integration {
		if !*jsonOutput {
			fmt.Fprintf(out, "%s\n", newPalette().dim("running tests…"))
		}
		report.AttachTests(doctor.RunTests(".", *integration, *testTimeout))
	}
	verdict := func() error {
		if report.Tests != nil && !report.Tests.Passed {
			return fmt.Errorf("tests failed (%s)", report.Tests.Command)
		}
		return scoreThresholdError(report.Score, *failUnder)
	}
	if *jsonOutput {
		if err := json.NewEncoder(out).Encode(report); err != nil {
			return err
		}
		return verdict()
	}
	p := newPalette()
	section(out, "Project Score")
	fmt.Fprintf(out, "  %s %s  %s\n", p.amber(strconv.Itoa(report.Score)+"/"+strconv.Itoa(report.Max)), p.silver(report.Grade), scoreBar(report.Score, report.Max))
	fmt.Fprintf(out, "  %s\n", p.dim("measures "+report.Scope))
	if t := report.Tests; t != nil {
		if t.Passed {
			fmt.Fprintf(out, "  %s %s\n", p.ok("tests pass"), p.dim(fmt.Sprintf("%d package(s), %s", t.Packages, t.Command)))
		} else {
			fmt.Fprintf(out, "  %s %s\n", p.fail("tests FAIL"), p.dim(t.Command))
			for _, pkg := range t.FailedPackages {
				fmt.Fprintf(out, "    %s %s\n", p.fail("-"), pkg)
			}
			if t.Error != "" {
				for _, line := range strings.Split(t.Error, "\n") {
					fmt.Fprintf(out, "    %s\n", p.dim(line))
				}
			}
		}
	}
	fmt.Fprintln(out)
	for _, category := range report.Categories {
		fmt.Fprintf(out, "  %-14s %s %2d/%d\n", category.Name, scoreBar(category.Score, category.Max), category.Score, category.Max)
	}
	fmt.Fprintln(out)
	section(out, "Recommended Next Steps")
	recommendations := 0
	for _, category := range report.Categories {
		for _, check := range category.Checks {
			if check.OK {
				continue
			}
			recommendations++
			fmt.Fprintf(out, "  %s %-14s %s\n", p.amber("+"), p.dim(category.Name), p.silver(check.Recommendation))
		}
	}
	if recommendations == 0 {
		fmt.Fprintf(out, "  %s\n", p.ok("All score checks passed."))
	}
	fmt.Fprintln(out)
	section(out, "Not Measured")
	for _, item := range report.NotMeasured {
		fmt.Fprintf(out, "  %s %s\n", p.dim("-"), p.dim(item))
	}
	fmt.Fprintf(out, "  %s\n", p.dim("A full score is not a release gate; use tests and real-environment checks for that."))
	return verdict()
}

func scoreThresholdError(score, threshold int) error {
	if threshold > 0 && score < threshold {
		return fmt.Errorf("project score %d is below required threshold %d", score, threshold)
	}
	return nil
}

// bannerAllowed reports whether the startup logo should print. It is suppressed
// for machine/JSON output, when GOKUB_NO_BANNER or a CI environment is set, or
// when stdout is not an interactive terminal (piped into a file, a pager, or an
// AI agent).
func bannerAllowed(args []string, out io.Writer) bool {
	if machineOutputMode(args) {
		return false
	}
	if os.Getenv("GOKUB_NO_BANNER") != "" || os.Getenv("CI") != "" {
		return false
	}
	file, ok := out.(*os.File)
	return ok && terminalAvailable(file)
}

func machineOutputMode(args []string) bool {
	if len(args) < 1 {
		return false
	}
	if args[0] == "completion" && len(args) == 2 && args[1] != "install" {
		return true
	}
	if args[0] == "version" && len(args) == 2 && args[1] == "--json" {
		return true
	}
	if args[0] == "status" && len(args) == 2 && args[1] == "--json" {
		return true
	}
	if args[0] == "context" {
		return true
	}
	if len(args) < 2 {
		return false
	}
	if args[0] == "score" && contains(args[1:], "--json") {
		return true
	}
	if args[0] == "doctor" && contains(args[1:], "--json") {
		return true
	}
	if args[0] == "upgrade" && contains(args[1:], "--json") {
		return true
	}
	if args[0] == "update" && contains(args[1:], "--json") {
		return true
	}
	if args[0] != "graph" {
		return false
	}
	for index, arg := range args[1:] {
		if arg == "--format=json" || arg == "--format=mermaid" {
			return true
		}
		if arg == "--format" && index+2 < len(args) && (args[index+2] == "json" || args[index+2] == "mermaid") {
			return true
		}
	}
	return false
}

func scoreBar(score, max int) string {
	const width = 10
	filled := 0
	if max > 0 {
		filled = score * width / max
	}
	return "[" + strings.Repeat("#", filled) + strings.Repeat(".", width-filled) + "]"
}

func runGraph(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("graph", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	format := fs.String("format", "text", "output format: text, mermaid, or json")
	includeTests := fs.Bool("include-tests", false, "include dependencies from Go test files")
	check := fs.Bool("check", false, "fail on dependency cycles or architecture boundary violations")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || (*format != "text" && *format != "mermaid" && *format != "json") {
		return fmt.Errorf("usage: gokub graph [--format text|mermaid|json] [--include-tests] [--check]")
	}
	if *check && *format == "mermaid" {
		return fmt.Errorf("--check cannot be combined with --format mermaid; use text or json")
	}
	graph, err := projectgraph.Build(".", *includeTests)
	if err != nil {
		return fmt.Errorf("build dependency graph: %w", err)
	}
	switch *format {
	case "json":
		if *check {
			analysis := projectgraph.Analyze(graph)
			if err := json.NewEncoder(out).Encode(analysis); err != nil {
				return err
			}
			return graphCheckError(analysis)
		}
		return json.NewEncoder(out).Encode(graph)
	case "mermaid":
		_, err = io.WriteString(out, projectgraph.Mermaid(graph))
		return err
	default:
		p := newPalette()
		section(out, "Dependency Graph")
		fmt.Fprintf(out, "  %s %s\n", p.dim("module"), p.silver(graph.Module))
		fmt.Fprintf(out, "  %s %d  %s %d\n\n", p.dim("packages"), len(graph.Nodes), p.dim("dependencies"), len(graph.Edges))
		if len(graph.Edges) == 0 {
			fmt.Fprintf(out, "  %s\n", p.dim("No internal package dependencies found."))
		} else {
			for _, edge := range graph.Edges {
				fmt.Fprintf(out, "  %s %s %s\n", p.silver(shortPackage(graph.Module, edge.From)), p.cyan("->"), p.amber(shortPackage(graph.Module, edge.To)))
			}
		}
		if !*check {
			return nil
		}
		analysis := projectgraph.Analyze(graph)
		fmt.Fprintln(out)
		section(out, "Architecture Check")
		if analysis.OK {
			fmt.Fprintf(out, "  %s\n", p.ok("No cycles or boundary violations found."))
			return nil
		}
		for _, violation := range analysis.Violations {
			fmt.Fprintf(out, "  [%s] %s\n", p.fail(violation.Type), p.silver(violation.Message))
		}
		return graphCheckError(analysis)
	}
}

func graphCheckError(analysis projectgraph.Analysis) error {
	if !analysis.OK {
		return fmt.Errorf("dependency graph has %d architecture violation(s)", len(analysis.Violations))
	}
	return nil
}

func shortPackage(module, packagePath string) string {
	if packagePath == module {
		return filepath.Base(module)
	}
	return strings.TrimPrefix(packagePath, module+"/")
}

func runUpgrade(args []string, in io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	checkOnly := fs.Bool("check", false, "show the upgrade plan without applying it")
	yes := fs.Bool("yes", false, "apply without confirmation")
	jsonOutput := fs.Bool("json", false, "write machine-readable JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: gokub upgrade [--check] [--yes] [--json]")
	}
	plan, err := projectupgrade.Check(".", gokub.Version)
	if err != nil {
		return fmt.Errorf("check project upgrade: %w", err)
	}
	if *jsonOutput && (!*yes || *checkOnly) {
		return json.NewEncoder(out).Encode(plan)
	}
	if !*jsonOutput {
		renderUpgradePlan(out, plan)
	}
	if !plan.NeedsUpgrade || *checkOnly {
		return nil
	}
	if !*yes && (os.Getenv("CI") != "" || os.Getenv("GOKUB_YES") != "") {
		*yes = true
	}
	if !*yes {
		inFile, ok := in.(*os.File)
		if !ok || !terminalAvailable(inFile) {
			return fmt.Errorf("upgrade needs confirmation; re-run with --yes (or set CI=1 / GOKUB_YES=1) to apply non-interactively")
		}
		choice := newPrompter(in, out, 1).choice("Apply upgrade", []string{"no", "yes"}, "no")
		if choice != "yes" {
			fmt.Fprintln(out, newPalette().dim("Upgrade cancelled. No files changed."))
			return nil
		}
	}
	result, err := projectupgrade.Apply(".", gokub.Version)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(out).Encode(result)
	}
	success(out, "upgraded project manifest")
	fmt.Fprintf(out, "  %s %s\n", newPalette().dim("backup"), newPalette().silver(result.BackupPath))
	return nil
}

func renderUpgradePlan(out io.Writer, plan projectupgrade.Plan) {
	p := newPalette()
	section(out, "Project Upgrade")
	fmt.Fprintf(out, "  %s %d -> %d\n", p.dim("schema   "), plan.CurrentSchema, plan.TargetSchema)
	current := plan.CurrentGenerator
	if current == "" {
		current = "unversioned"
	}
	fmt.Fprintf(out, "  %s %s -> %s\n", p.dim("generator"), current, plan.TargetGenerator)
	if !plan.NeedsUpgrade {
		fmt.Fprintf(out, "\n  %s\n", p.ok("Project metadata is current."))
		return
	}
	fmt.Fprintln(out)
	for _, change := range plan.Changes {
		fmt.Fprintf(out, "  %s %s\n", p.amber("+"), p.silver(change))
	}
	fmt.Fprintf(out, "\n  %s\n", p.dim("Only .gokub.yaml changes; a backup is created before apply."))
}

func runUpdate(args []string, in io.Reader, out io.Writer) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	repo := fs.String("repo", repository(), "GitHub repository")
	checkOnly := fs.Bool("check", false, "check latest release without installing")
	yes := fs.Bool("yes", false, "install without confirmation")
	jsonOutput := fs.Bool("json", false, "write machine-readable output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: gokub update [--check] [--yes] [--json] [--repo owner/repo]")
	}
	executable, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate GOKUB executable: %w", err)
	}
	plan, err := selfupdate.Check(selfupdate.Options{
		Repository: *repo, CurrentVersion: gokub.Version, Executable: executable,
	})
	if err != nil {
		return err
	}
	if *jsonOutput && (!*yes || *checkOnly) {
		return json.NewEncoder(out).Encode(plan)
	}
	if !*jsonOutput {
		renderSelfUpdatePlan(out, plan)
	}
	if !plan.Update || *checkOnly {
		return nil
	}
	if !*yes {
		selected := newPrompter(in, out, 1).choice("Install update", []string{"no", "yes"}, "no")
		if selected != "yes" {
			fmt.Fprintln(out, newPalette().dim("Update cancelled. No files changed."))
			return nil
		}
	}
	result, err := selfupdate.Apply(plan, nil)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(out).Encode(result)
	}
	success(out, "updated GOKUB %s -> %s", result.Previous, result.Installed)
	fmt.Fprintf(out, "  %s %s\n", newPalette().dim("binary"), newPalette().silver(result.Executable))
	return nil
}

func renderSelfUpdatePlan(out io.Writer, plan selfupdate.Plan) {
	p := newPalette()
	section(out, "CLI Update")
	fmt.Fprintf(out, "  %s %s\n  %s %s\n", p.dim("current"), p.silver(plan.Current), p.dim("latest "), p.amber(plan.Latest))
	if !plan.Update {
		fmt.Fprintf(out, "\n  %s\n", p.ok("GOKUB is up to date."))
		return
	}
	fmt.Fprintf(out, "  %s %s\n\n", p.dim("asset  "), p.silver(plan.ArchiveName))
	fmt.Fprintf(out, "  %s\n", p.dim("The release archive is checksum-verified before atomic replacement."))
}

func repository() string {
	if value := os.Getenv("GOKUB_REPOSITORY"); value != "" {
		return value
	}
	return gokub.Repository
}

type prompter struct {
	reader *bufio.Reader
	input  *os.File
	out    io.Writer
	step   int
	total  int
}

func newPrompter(in io.Reader, out io.Writer, total int) *prompter {
	input, _ := in.(*os.File)
	return &prompter{reader: bufio.NewReader(in), input: input, out: out, total: total}
}

func (p *prompter) ask(label, fallback string) string {
	step := p.nextStep()
	return promptStepReader(p.reader, p.out, step, p.total, label, fallback)
}

// menuChoice renders an interactive choice for the looping command center. It
// returns ok=false when the input ends (EOF or a closed terminal) so the caller
// can leave the loop instead of blocking on the next keypress.
func (p *prompter) menuChoice(label string, options []string, fallback string) (string, bool) {
	step := p.nextStep()
	if p.input != nil && terminalAvailable(p.input) {
		return p.choiceInteractive(step, label, options, fallback)
	}
	return fallback, false
}

func (p *prompter) choice(label string, options []string, fallback string) string {
	step := p.nextStep()
	if p.input != nil && terminalAvailable(p.input) {
		if value, ok := p.choiceInteractive(step, label, options, fallback); ok {
			return value
		}
	}

	pal := newPalette()
	fmt.Fprintf(p.out, "\n%s %s\n", stepBadge(pal, step, p.total), pal.silver(label))
	for i, option := range options {
		marker := " "
		if option == fallback {
			marker = "recommended"
		}
		fmt.Fprintf(p.out, "  %d. %-14s %s\n", i+1, pal.amber(option), pal.dim(marker))
	}
	value := promptReader(p.reader, p.out, "Select "+label, fallback)
	if index, err := strconv.Atoi(value); err == nil && index >= 1 && index <= len(options) {
		return options[index-1]
	}
	for _, option := range options {
		if strings.EqualFold(value, option) {
			return option
		}
	}
	return fallback
}

func (p *prompter) choiceInteractive(step int, label string, options []string, fallback string) (string, bool) {
	selected := selectedIndex(options, fallback)
	lines := renderChoice(p.out, step, p.total, label, options, fallback, selected)
	for {
		key, ok, err := readImmediateKey(p.input)
		if err != nil || !ok {
			return "", false
		}
		switch key {
		case keyEnter:
			clearLines(p.out, lines)
			renderSelected(p.out, step, p.total, label, options[selected])
			return options[selected], true
		case keyCtrlC:
			clearLines(p.out, lines)
			renderSelected(p.out, step, p.total, label, fallback)
			return fallback, true
		case keyUp:
			if selected == 0 {
				selected = len(options) - 1
			} else {
				selected--
			}
		case keyDown:
			selected = (selected + 1) % len(options)
		default:
			if key >= '1' && key <= '9' {
				index := int(key - '1')
				if index >= 0 && index < len(options) {
					selected = index
					clearLines(p.out, lines)
					renderSelected(p.out, step, p.total, label, options[selected])
					return options[selected], true
				}
			} else {
				fmt.Fprint(p.out, "\a")
			}
		}
		clearLines(p.out, lines)
		lines = renderChoice(p.out, step, p.total, label, options, fallback, selected)
	}
}

func renderChoice(out io.Writer, step, total int, label string, options []string, fallback string, selected int) int {
	pal := newPalette()
	fmt.Fprintf(out, "\n%s %s %s\n", stepBadge(pal, step, total), pal.silver(label), pal.dim("default: "+fallback))
	for i, option := range options {
		cursor := "  "
		value := " " + option + " "
		if i == selected {
			cursor = pal.cyan(">")
			value = pal.selected(value)
		} else {
			value = pal.silver(value)
		}
		marker := ""
		if option == fallback {
			marker = pal.dim(" recommended")
		}
		fmt.Fprintf(out, "  %s  %s%s\n", cursor, value, marker)
	}
	fmt.Fprintf(out, "%s\n", pal.dim("  Up/Down to move, Enter to select. Number keys still work."))
	return len(options) + 3
}

func renderSelected(out io.Writer, step, total int, label, value string) {
	pal := newPalette()
	fmt.Fprintf(out, "%s %s %s\n", stepBadge(pal, step, total), pal.silver(label+":"), pal.amber(value))
}

func clearLines(out io.Writer, lines int) {
	fmt.Fprintf(out, "\x1b[%dA\x1b[J", lines)
}

func (p *prompter) nextStep() int {
	p.step++
	return p.step
}

func stepBadge(p palette, step, total int) string {
	return p.cyan(fmt.Sprintf("[%d/%d]", step, total))
}

func selectedIndex(options []string, fallback string) int {
	for i, option := range options {
		if option == fallback {
			return i
		}
	}
	return 0
}

func newWizardTotal(wizard bool, argCount int, positionalName string, module string, setFlags map[string]bool) int {
	if !wizard {
		return 0
	}
	total := 0
	if positionalName == "" && argCount == 0 {
		total++
	}
	if module == "" {
		total++
	}
	for _, name := range []string{"go-version", "framework", "database", "messaging", "agents", "recipe"} {
		if !setFlags[name] {
			total++
		}
	}
	// A template is only asked when community templates are installed.
	if !setFlags["template"] {
		if names, err := customtemplates.Names(); err == nil && len(names) > 0 {
			total++
		}
	}
	return total
}

func renderProjectSummary(out io.Writer, m manifest.Manifest, recipe string) {
	pal := newPalette()
	if recipe == "" {
		recipe = "none"
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, pal.cyan("Project Profile"))
	fmt.Fprintf(out, "  %s %s\n", pal.dim("name        "), pal.silver(m.Name))
	fmt.Fprintf(out, "  %s %s\n", pal.dim("module      "), pal.silver(m.Module))
	fmt.Fprintf(out, "  %s %s %s\n", pal.dim("go          "), pal.amber(m.GoVersion), pal.dim(goversion.Description(m.GoVersion)))
	fmt.Fprintf(out, "  %s %s\n", pal.dim("framework   "), pal.silver(m.Framework))
	fmt.Fprintf(out, "  %s %s\n", pal.dim("database    "), pal.silver(m.Database))
	fmt.Fprintf(out, "  %s %s\n", pal.dim("messaging   "), pal.silver(m.Messaging))
	fmt.Fprintf(out, "  %s %s\n", pal.dim("vibe coding "), pal.silver(m.Agents))
	fmt.Fprintf(out, "  %s %s\n\n", pal.dim("recipe      "), pal.amber(recipe))
}

func visitedFlags(fs *flag.FlagSet) map[string]bool {
	visited := map[string]bool{}
	fs.Visit(func(f *flag.Flag) {
		visited[f.Name] = true
	})
	return visited
}

func wizardHeader(out io.Writer) {
	p := newPalette()
	fmt.Fprintln(out, p.cyan("GOKUB Project Wizard"))
	fmt.Fprintln(out, p.dim("Use Enter for recommended values. Use Up/Down in menus."))
	fmt.Fprintln(out)
}

func promptReader(reader *bufio.Reader, out io.Writer, label, fallback string) string {
	return promptStepReader(reader, out, 0, 0, label, fallback)
}

func promptStepReader(reader *bufio.Reader, out io.Writer, step, total int, label, fallback string) string {
	p := newPalette()
	if step > 0 && total > 0 {
		fmt.Fprintf(out, "%s %s %s\n", stepBadge(p, step, total), p.silver(label), p.dim("default: "+fallback))
		fmt.Fprintf(out, "%s ", p.cyan(">"))
	} else {
		fmt.Fprintf(out, "%s %s %s ", p.cyan("?"), p.silver(label), p.dim("["+fallback+"]"))
	}
	value, _ := reader.ReadString('\n')
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func usage(out io.Writer) {
	exe := filepath.Base(os.Args[0])
	p := newPalette()
	banner(out)
	section(out, "Commands")
	commandLine(out, exe+" init [path]", "adopt an existing Go project and install agent skills")
	commandLine(out, exe+" new", "start the step-by-step project wizard")
	commandLine(out, exe+" new [name] [--recipe event-driven]", "create from flags for scripts")
	commandLine(out, exe+" add <feature> [name]", "add a capability or CRUD module")
	commandLine(out, exe+" remove <feature>", "remove a capability from the manifest")
	commandLine(out, exe+" enable <capability> [provider]", "enable a capability with provider selection")
	commandLine(out, exe+" disable <capability> [provider]", "disable a capability or provider")
	commandLine(out, exe+" switch <capability> <provider>", "replace a capability provider")
	commandLine(out, exe+" status", "show project and capability state")
	commandLine(out, exe+" context", "compact project map (stack + domains) for humans and AI")
	commandLine(out, exe+" doctor", "check project health")
	commandLine(out, exe+" score", "measure architecture, security, testing, and operations")
	commandLine(out, exe+" graph", "visualize internal Go package dependencies")
	commandLine(out, exe+" upgrade", "safely migrate project metadata")
	commandLine(out, exe+" update", "checksum-verify and install a CLI release")
	commandLine(out, exe+" recipe [list|add <name>]", "manage capability bundles")
	commandLine(out, exe+" template [list|install|add|remove]", "manage local and community project templates")
	commandLine(out, exe+" plugin [list|create|install|pack|verify|run|remove]", "manage explicit local CLI plugins")
	commandLine(out, exe+" skill [list|install|remove]", "manage Codex, Claude, Copilot, and agent skills")
	commandLine(out, exe+" completion install [shell]", "enable Bash, Zsh, or Fish tab completion")
	commandLine(out, exe+" ai \"<request>\"", "plan and build with Claude Code, under GOKUB rules and skills")
	commandLine(out, exe+" ai adopt [path]", "map an existing project so GOKUB generates code that fits it")
	commandLine(out, exe+" agent init [--provider <agent>]", "create AI agent guidance and MCP files")
	commandLine(out, exe+" mcp serve", "expose project tools to Codex, Claude, and MCP agents")
	commandLine(out, exe+" version [--json]", "show version, build provenance, and platform")
	commandLine(out, exe+" uninstall", "remove the installed GOKUB CLI")
	fmt.Fprintln(out)
	fmt.Fprintf(out, "%s %s\n\n", p.dim("Details:"), p.amber(exe+" help <command>"))
}

func help(args []string, out io.Writer) {
	if len(args) == 0 {
		usage(out)
		return
	}
	p := newPalette()
	topic := args[0]
	section(out, strings.ToUpper(topic[:1])+topic[1:])
	switch args[0] {
	case "init":
		commandLine(out, "gokub init [path]", "adopt an existing Go module without changing application source")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Flags"))
		commandLine(out, "--provider <agent>", "all|codex|claude|copilot|gemini|portable")
		commandLine(out, "--name <name>", "override the project name inferred from the folder")
		commandLine(out, "--framework <name>", "override detected framework")
		commandLine(out, "--database <name>", "override detected database")
		commandLine(out, "--messaging <name>", "override detected messaging provider")
		commandLine(out, "--architecture <name>", "override detected architecture")
		commandLine(out, "--style <name>", "override monolith or microservices detection")
		commandLine(out, "--force", "refresh GOKUB-managed agent files; application source is never replaced")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Examples"))
		commandLine(out, "gokub init", "initialize the current Go module")
		commandLine(out, "gokub init ./my-api --provider all", "initialize another local project")
		commandLine(out, "gokub init --framework gin --database postgres", "override auto-detection")
	case "new":
		commandLine(out, "gokub new", "start the step-by-step project wizard")
		commandLine(out, "gokub new [name] [flags]", "create from flags for scripts")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Flags"))
		commandLine(out, "--module <path>", "Go module path")
		commandLine(out, "--go-version <major.minor>", "Go version, default "+goversion.Recommended+" (go.mod pinned to "+goversion.SecurityFloor+")")
		commandLine(out, "--template <name>", "project template, default gin-clean")
		commandLine(out, "--style <name>", "project style: monolith or microservices")
		commandLine(out, "--framework <name>", "web framework, default gin")
		commandLine(out, "--database <name>", "database provider, default postgres")
		commandLine(out, "--architecture <name>", "architecture style, default clean")
		commandLine(out, "--messaging <name>", "messaging provider, default none")
		commandLine(out, "--agents <name>", "AI assistants: all|codex|claude|copilot|gemini|none")
		commandLine(out, "--recipe <name>", "apply a recipe during creation")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Examples"))
		commandLine(out, "gokub new", "")
		commandLine(out, "gokub new payment-api --module github.com/acme/payment-api", "")
		commandLine(out, "gokub new payment-api --recipe event-driven", "")
	case "add":
		commandLine(out, "gokub add <feature> [name]", "add a capability or CRUD module")
		commandLine(out, "gokub add model", "choose a JSON file and model name interactively")
		commandLine(out, "gokub add model <name> --from <file.json>", "generate a Go model from JSON or JSON Schema")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Features"))
		for _, name := range catalog.FeatureNames() {
			feature := catalog.Features[name]
			commandLine(out, feature.Name, feature.Description)
		}
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Examples"))
		commandLine(out, "gokub add auth", "")
		commandLine(out, "gokub add crud product", "")
		commandLine(out, `gokub add crud order --fields "customer:string,total:float64,paidAt:time"`, "")
		commandLine(out, "gokub add crud --from-sql schema.sql", "derive fields from an existing table")
		commandLine(out, "gokub add endpoint order upsert --method POST", "scaffold a non-CRUD route + service stub")
		commandLine(out, "gokub add crud order --auth", "protect routes with JWT RequireAuth")
		commandLine(out, "gokub add crud order --seed", "generate a sample-data seeder + cmd/seed-order")
		commandLine(out, "gokub add kafka", "")
		commandLine(out, "gokub add model user --from user.json", "")
	case "remove":
		commandLine(out, "gokub remove <feature>", "remove a feature from .gokub.yaml")
		fmt.Fprintln(out, p.dim("Generated files are kept for review."))
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Example"))
		commandLine(out, "gokub remove kafka", "")
	case "enable":
		commandLine(out, "gokub enable <capability> [provider]", "enable a capability with provider selection")
		commandLine(out, "--dry-run", "show the diff of every file it would create or edit; write nothing")
		commandLine(out, "--manifest-only", "record an already hand-wired provider in .gokub.yaml; generate nothing")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Capabilities"))
		for _, name := range catalog.CapabilityNames() {
			capability := catalog.Capabilities[name]
			commandLine(out, capability.Name, capability.Description+" ["+strings.Join(capability.Providers, ", ")+"]")
		}
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Examples"))
		commandLine(out, "gokub enable messaging", "")
		commandLine(out, "gokub enable messaging kafka", "")
		commandLine(out, "gokub enable authentication", "")
		commandLine(out, "gokub enable cache redis --dry-run", "")
		commandLine(out, "gokub enable cache redis --manifest-only", "")
	case "disable":
		commandLine(out, "gokub disable <capability> [provider]", "disable a capability or provider")
		commandLine(out, "--dry-run", "show the diff; write nothing")
		fmt.Fprintln(out, p.dim("Generated files are kept for review."))
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Examples"))
		commandLine(out, "gokub disable messaging", "")
		commandLine(out, "gokub disable messaging kafka", "")
		commandLine(out, "gokub disable cache", "")
	case "switch":
		commandLine(out, "gokub switch <capability> <provider>", "replace a capability provider")
		commandLine(out, "--dry-run", "show the diff; write nothing")
		commandLine(out, "--manifest-only", "record the new provider without generating files")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Examples"))
		commandLine(out, "gokub switch messaging rabbitmq", "")
		commandLine(out, "gokub switch messaging kafka", "")
	case "status":
		commandLine(out, "gokub status", "show project and capability state")
		commandLine(out, "gokub status --json", "write project and capability state as machine-readable JSON")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Example"))
		commandLine(out, "gokub status", "")
	case "context":
		commandLine(out, "gokub context", "compact project map: stack + domains, routes, and fields")
		commandLine(out, "gokub context --json", "same map as machine-readable JSON for AI agents")
	case "doctor":
		commandLine(out, "gokub doctor", "check project structure, manifest readability, and generated folders")
		commandLine(out, "gokub doctor --json", "write the check summary as machine-readable JSON")
	case "score":
		commandLine(out, "gokub score", "show the project health score and recommended next steps")
		commandLine(out, "gokub score --json", "write the score report as machine-readable JSON")
		commandLine(out, "gokub score --fail-under 80", "fail CI when the project score is below the threshold")
	case "graph":
		commandLine(out, "gokub graph", "show internal package dependencies")
		commandLine(out, "gokub graph --format mermaid", "write a Mermaid flowchart")
		commandLine(out, "gokub graph --format json", "write a machine-readable graph")
		commandLine(out, "--include-tests", "include imports from Go test files")
		commandLine(out, "--check", "fail on import cycles and clean-architecture boundary violations")
	case "upgrade":
		commandLine(out, "gokub upgrade", "preview and confirm a safe project migration")
		commandLine(out, "gokub upgrade --check", "show the migration plan without writing files")
		commandLine(out, "gokub upgrade --yes", "apply the migration without confirmation")
		commandLine(out, "gokub upgrade --json", "write a machine-readable migration plan")
	case "update":
		commandLine(out, "gokub update", "check, confirm, and atomically install the latest release")
		commandLine(out, "gokub update --check", "check without changing the executable")
		commandLine(out, "gokub update --yes", "install without interactive confirmation")
		commandLine(out, "gokub update --json", "write a machine-readable update plan")
		commandLine(out, "--repo <owner/repo>", "override the GitHub release repository")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Example"))
		commandLine(out, "gokub update --check --repo ongyoo/gokub", "")
	case "recipe":
		commandLine(out, "gokub recipe list", "list capability bundles")
		commandLine(out, "gokub recipe add <name>", "install multiple capabilities")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Recipes"))
		for _, name := range catalog.RecipeNames() {
			recipe := catalog.Recipes[name]
			commandLine(out, recipe.Name, recipe.Description)
		}
	case "ai":
		commandLine(out, "gokub ai \"<request>\"", "plan the change with Claude Code, then apply it on confirmation")
		commandLine(out, "gokub ai adopt [path]", "survey an existing project and record .gokub/conventions.md")
		commandLine(out, "gokub ai rules", "print the rules GOKUB hands the agent on every run")
		commandLine(out, "gokub ai checks [--run]", "show, or run, the verification suite detected for this project")
		commandLine(out, "gokub ai adopt --check", "report whether the recorded conventions are still current")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Flags"))
		commandLine(out, "--path <dir>", "project directory, default the current one")
		commandLine(out, "--yes", "skip the plan step and apply directly")
		commandLine(out, "--model <name>", "Claude model, e.g. opus or sonnet")
		commandLine(out, "--continue", "continue the previous Claude session in this directory")
		commandLine(out, "--dry-run", "print the claude command instead of running it")
		commandLine(out, "--raw", "stream Claude's own output instead of the GOKUB transcript")
		commandLine(out, "--no-skills", "do not install or refresh the GOKUB agent skills")
		commandLine(out, "--no-verify", "skip the gofmt, build, vet, and test checks GOKUB runs after applying")
		commandLine(out, "--repair <n>", "how many times the agent may retry after a failed check, default 1")
		commandLine(out, "--no-learn", "do not record what a repaired failure taught")
		commandLine(out, "--once", "stop after one request instead of asking for the next")
		commandLine(out, "-- <claude flags>", "everything after -- is passed to claude untouched")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Examples"))
		commandLine(out, "gokub ai adopt", "map this repository before the first build")
		commandLine(out, "gokub ai \"add an orders resource with total and status\"", "plan, confirm, build")
		commandLine(out, "gokub ai --yes \"add pagination to the products list\"", "build without the plan step")
		commandLine(out, "gokub ai checks --run", "run the project's own verification suite")
		fmt.Fprintln(out)
		fmt.Fprintf(out, "  %s\n", p.dim("Requires the Claude Code CLI: npm install -g @anthropic-ai/claude-code"))
	case "agent":
		commandLine(out, "gokub agent init [--provider <agent>]", "create AI agent guidance and skills")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Files"))
		commandLine(out, "codex", "AGENTS.md and .codex/config.toml")
		commandLine(out, "claude", "CLAUDE.md and .mcp.json")
		commandLine(out, "copilot", ".github skills and repository instructions")
		commandLine(out, "gemini", "portable skills and GEMINI.md")
		commandLine(out, "portable", "portable .agents/skills pack")
		commandLine(out, "all", "guidance and MCP configuration for both agents")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Examples"))
		commandLine(out, "gokub agent init", "")
		commandLine(out, "gokub agent init --provider codex", "")
		commandLine(out, "gokub agent init --provider claude", "")
	case "template":
		commandLine(out, "gokub template search [query]", "search GitHub repositories tagged gokub-template")
		commandLine(out, "gokub template search [query] --install", "choose and install a search result")
		commandLine(out, "gokub template install <owner/repo>", "install a community template from GitHub")
		commandLine(out, "--ref <tag>", "pin a Git branch or tag")
		commandLine(out, "--subdir <path>", "install one template from a repository subdirectory")
		commandLine(out, "--name <name>", "choose the local template name")
		commandLine(out, "gokub template create <name> [--from dir]", "turn a project into a template automatically")
		commandLine(out, "gokub template add <path>", "install a folder using its directory name")
		commandLine(out, "gokub template add <name> <path>", "install a folder with a custom name")
		commandLine(out, "gokub template list", "list installed custom templates")
		commandLine(out, "gokub template remove <name>", "remove an installed custom template")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Template placeholders"))
		for _, placeholder := range []string{"{{project_name}}", "{{module}}", "{{template}}", "{{style}}", "{{framework}}", "{{database}}", "{{architecture}}", "{{messaging}}"} {
			commandLine(out, placeholder, "")
		}
	case "plugin":
		commandLine(out, "gokub plugin create <name>", "scaffold a versioned Go plugin")
		commandLine(out, "gokub plugin install <path>", "install a built plugin folder")
		commandLine(out, "gokub plugin pack [path]", "create a reproducible archive and SHA-256 file")
		commandLine(out, "gokub plugin verify <archive>", "verify an artifact against its checksum file")
		commandLine(out, "gokub plugin list", "list installed plugins and commands")
		commandLine(out, "gokub plugin run <name> [command]", "explicitly execute an installed plugin")
		commandLine(out, "gokub plugin remove <name>", "remove an installed plugin")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Security"))
		fmt.Fprintln(out, p.dim("  Installing does not execute a plugin. Review third-party code before running it."))
	case "skill", "skills":
		commandLine(out, "gokub skill install", "install gokub-project for all supported agents")
		commandLine(out, "gokub skill install --agent codex", "install the portable Codex project skill")
		commandLine(out, "gokub skill install --agent claude", "install the Claude project skill")
		commandLine(out, "gokub skill install --agent copilot", "install the GitHub Copilot project skill")
		commandLine(out, "gokub skill install --agent gemini", "install portable skill and Gemini guidance")
		commandLine(out, "gokub skill list", "show skill installation status")
		commandLine(out, "gokub skill remove --agent all", "remove installed skill directories")
		commandLine(out, "--force", "replace existing skill and instruction files")
	case "mcp":
		commandLine(out, "gokub mcp serve", "start the GOKUB MCP server over stdio")
		commandLine(out, "gokub mcp install", "print setup for each AI client")
		commandLine(out, "gokub mcp install --client cursor", "auto-link into Claude Desktop/Code, Codex, or Cursor")
		fmt.Fprintln(out)
		fmt.Fprintln(out, p.silver("Generated agent configuration"))
		commandLine(out, ".codex/config.toml", "Codex project MCP configuration")
		commandLine(out, ".mcp.json", "Claude and compatible MCP client configuration")
	case "completion":
		commandLine(out, "gokub completion install", "detect the current shell and install completion")
		commandLine(out, "gokub completion install <shell>", "install completion for bash, zsh, or fish")
		commandLine(out, "gokub completion <shell>", "print a completion script to stdout")
	case "version":
		commandLine(out, "gokub version", "show CLI version and build provenance")
		commandLine(out, "gokub version --json", "write build metadata as machine-readable JSON")
	case "uninstall":
		commandLine(out, "gokub uninstall", "confirm and remove the current CLI executable")
		commandLine(out, "gokub uninstall --yes", "uninstall without an interactive prompt")
		commandLine(out, "gokub uninstall --purge", "also remove custom templates and ~/.gokub data")
	default:
		fmt.Fprintf(out, "unknown help topic %q\n\n", args[0])
		usage(out)
	}
	fmt.Fprintln(out)
}
