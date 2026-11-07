package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/ongyoo/gokub/internal/agentskills"
	"github.com/ongyoo/gokub/internal/aiagent"
	"github.com/ongyoo/gokub/internal/manifest"
)

// runAI drives Claude Code headlessly with GOKUB's rules and skills loaded:
// `gokub ai adopt` maps a repository GOKUB did not generate, and `gokub ai
// "<request>"` builds against that map.
func runAI(args []string, in io.Reader, out io.Writer) error {
	if len(args) > 0 {
		switch args[0] {
		case "adopt":
			return runAIAdopt(args[1:], in, out)
		case "rules":
			return runAIRules(args[1:], out)
		case "checks":
			return runAIChecks(args[1:], out)
		}
	}
	return runAIBuild(args, in, out)
}

type aiFlags struct {
	set        *flag.FlagSet
	path       *string
	model      *string
	yes        *bool
	apply      *bool
	dryRun     *bool
	raw        *bool
	continued  *bool
	skipSkills *bool
	skipVerify *bool
	skipLearn  *bool
	repairs    *int
	once       *bool
}

func newAIFlags(name string) aiFlags {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return aiFlags{
		set:        fs,
		path:       fs.String("path", ".", "project directory"),
		model:      fs.String("model", "", "Claude model to use (e.g. opus, sonnet)"),
		yes:        fs.Bool("yes", false, "skip the plan step and apply directly"),
		apply:      fs.Bool("apply", false, "alias for --yes"),
		dryRun:     fs.Bool("dry-run", false, "print the claude command instead of running it"),
		raw:        fs.Bool("raw", false, "stream Claude's own output instead of GOKUB's transcript"),
		continued:  fs.Bool("continue", false, "continue the previous Claude session in this directory"),
		skipSkills: fs.Bool("no-skills", false, "do not install or refresh the GOKUB agent skills"),
		skipVerify: fs.Bool("no-verify", false, "do not run the verification checks after applying"),
		skipLearn:  fs.Bool("no-learn", false, "do not record what a repaired failure taught"),
		repairs:    fs.Int("repair", 1, "how many times the agent may retry after a failed check"),
		once:       fs.Bool("once", false, "stop after one request instead of asking for the next"),
	}
}

// splitPassthrough separates GOKUB's own arguments from everything after `--`,
// which is handed to claude(1) untouched.
func splitPassthrough(args []string) (own, passthrough []string) {
	for i, arg := range args {
		if arg == "--" {
			return args[:i], args[i+1:]
		}
	}
	return args, nil
}

// session carries everything one `gokub ai` invocation needs across its turns,
// so a follow-up request reuses the same Claude session, rules, and checks.
type session struct {
	flags   aiFlags
	root    string
	reader  *bufio.Reader
	out     io.Writer
	options aiagent.Options
	checks  []aiagent.Check
	direct  bool
	chat    bool
}

func runAIBuild(args []string, in io.Reader, out io.Writer) error {
	own, passthrough := splitPassthrough(args)
	f := newAIFlags("ai")
	if err := f.set.Parse(own); err != nil {
		return err
	}
	root, err := aiRoot(*f.path)
	if err != nil {
		return err
	}
	reader := bufio.NewReader(in)
	interactive := aiInteractive(in)
	request := strings.TrimSpace(strings.Join(f.set.Args(), " "))
	if request == "" {
		if !interactive {
			return fmt.Errorf("usage: gokub ai \"<what to build>\" [flags]")
		}
		request = strings.TrimSpace(promptReader(reader, out, "What should GOKUB build?", ""))
		if request == "" {
			return fmt.Errorf("usage: gokub ai \"<what to build>\" [flags]")
		}
	}
	if _, err := aiagent.Locate(); err != nil {
		return err
	}
	if err := prepareAI(root, *f.skipSkills, out); err != nil {
		return err
	}
	if err := ensureConventions(root, f, reader, interactive, out); err != nil {
		return err
	}

	checks := aiagent.DetectChecks(root)
	s := &session{
		flags:  f,
		root:   root,
		reader: reader,
		out:    out,
		checks: checks,
		direct: *f.yes || *f.apply,
		chat:   interactive && !*f.once && !*f.dryRun,
		options: aiagent.Options{
			Root:         root,
			SystemPrompt: aiagent.BuildRules(root),
			Model:        *f.model,
			AllowedTools: aiagent.AllowedTools(checks),
			Continue:     *f.continued,
			Raw:          *f.raw,
			DryRun:       *f.dryRun,
			Passthrough:  passthrough,
		},
	}

	for {
		if err := s.turn(request); err != nil {
			return err
		}
		if !s.chat {
			return nil
		}
		next := strings.TrimSpace(promptReader(s.reader, out, "Next request (enter to finish)", ""))
		if next == "" || next == "exit" || next == "quit" {
			return nil
		}
		request = next
		// Every later turn builds on the session Claude has already loaded, and
		// on rules that may have just learned something.
		s.options.Continue = true
		s.options.SystemPrompt = aiagent.BuildRules(s.root)
	}
}

// turn runs one request end to end: plan, apply, verify, repair, learn.
func (s *session) turn(request string) error {
	p := newPalette()
	options := s.options
	if s.direct {
		options.PermissionMode = "acceptEdits"
		options.Prompt = request
		fmt.Fprintf(s.out, "%s %s\n\n", p.cyan("building"), p.silver(request))
		if err := aiagent.Run(context.Background(), options, s.out, os.Stderr); err != nil {
			return err
		}
		s.options.Continue = true
		return s.verifyAndRepair(request, true)
	}

	options.PermissionMode = "plan"
	options.Prompt = request + "\n\nProduce a plan only. Do not edit any file yet."
	fmt.Fprintf(s.out, "%s %s\n\n", p.cyan("planning"), p.silver(request))
	if err := aiagent.Run(context.Background(), options, s.out, os.Stderr); err != nil {
		return err
	}
	if options.DryRun {
		return nil
	}
	s.options.Continue = true
	fmt.Fprintln(s.out)
	if !confirm(s.reader, s.out, "Apply this plan?") {
		fmt.Fprintf(s.out, "%s\n", p.dim("nothing applied"))
		return nil
	}
	fmt.Fprintf(s.out, "\n%s\n\n", p.cyan("applying"))
	options.PermissionMode = "acceptEdits"
	options.Continue = true
	options.Prompt = "Implement the plan you just produced, then report what you changed."
	if err := aiagent.Run(context.Background(), options, s.out, os.Stderr); err != nil {
		return err
	}
	return s.verifyAndRepair(request, false)
}

// verifyAndRepair runs GOKUB's own checks over the changed tree and, when they
// fail, hands the real command output back to the same Claude session to fix.
// GOKUB runs the checks rather than trusting the agent's report: the agent's
// shell can be rewritten or denied by the host's hooks, so only the CLI's own
// run is evidence.
func (s *session) verifyAndRepair(request string, auto bool) error {
	if *s.flags.skipVerify || s.options.DryRun {
		return nil
	}
	p := newPalette()
	if len(s.checks) == 0 {
		fmt.Fprintf(s.out, "\n%s\n", p.dim("no verification checks detected for this project"))
		return nil
	}
	var firstFailures []aiagent.CheckResult
	for attempt := 0; ; attempt++ {
		fmt.Fprintf(s.out, "\n%s\n", p.cyan("verifying"))
		results := aiagent.Verify(context.Background(), s.root, s.checks)
		for _, result := range results {
			mark := p.ok("pass")
			if !result.OK {
				mark = p.fail("fail")
			}
			fmt.Fprintf(s.out, "  %s %s\n", mark, p.dim(result.Command()))
		}
		failed := aiagent.Failures(results)
		if len(failed) == 0 {
			success(s.out, "checks passed")
			s.learn(request, firstFailures)
			return nil
		}
		if attempt == 0 {
			firstFailures = failed
		}
		for _, result := range failed {
			fmt.Fprintf(s.out, "\n%s\n%s\n", p.silver("$ "+result.Command()), failureDetail(result))
		}
		if attempt >= *s.flags.repairs {
			return fmt.Errorf("verification failed: %s", strings.Join(failedNames(failed), ", "))
		}
		if !auto && !confirm(s.reader, s.out, "Send these failures back to the agent to fix?") {
			return fmt.Errorf("verification failed: %s", strings.Join(failedNames(failed), ", "))
		}
		fmt.Fprintf(s.out, "\n%s\n\n", p.cyan("repairing"))
		repair := s.options
		repair.Continue = true
		repair.PermissionMode = "acceptEdits"
		repair.Prompt = aiagent.RepairPrompt(failed)
		if err := aiagent.Run(context.Background(), repair, s.out, os.Stderr); err != nil {
			return err
		}
	}
}

// learn spends one short turn turning a repaired failure into a durable rule.
// A run that passed first time is skipped: it surprised nobody and has nothing
// to teach.
func (s *session) learn(request string, failed []aiagent.CheckResult) {
	if *s.flags.skipLearn || len(failed) == 0 {
		return
	}
	p := newPalette()
	fmt.Fprintf(s.out, "\n%s\n\n", p.cyan("learning"))
	lesson := s.options
	lesson.Continue = true
	lesson.PermissionMode = "acceptEdits"
	lesson.AllowedTools = aiagent.LearnAllowedTools
	lesson.Prompt = aiagent.LearnPrompt(request, failed)
	if err := aiagent.Run(context.Background(), lesson, s.out, os.Stderr); err != nil {
		fmt.Fprintf(s.out, "%s %v\n", p.dim("could not record the lesson:"), err)
	}
}

// ensureConventions keeps the agent from building against a map that is missing
// or out of date — the failure mode that makes generated code land in the wrong
// place.
func ensureConventions(root string, f aiFlags, reader *bufio.Reader, interactive bool, out io.Writer) error {
	if *f.dryRun {
		return nil
	}
	p := newPalette()
	state, reason := aiagent.Freshness(root)
	switch state {
	case aiagent.StateFresh:
		return nil
	case aiagent.StateMissing:
		fmt.Fprintf(out, "%s %s\n", p.dim("conventions"), p.silver(reason))
		if !interactive {
			fmt.Fprintf(out, "  %s\n\n", p.dim("run `gokub ai adopt` first so generated code fits this repository"))
			return nil
		}
		if !confirm(reader, out, "Survey the repository first?") {
			fmt.Fprintln(out)
			return nil
		}
	default:
		fmt.Fprintf(out, "%s %s\n", p.fail("stale"), p.silver(reason))
		if !interactive {
			fmt.Fprintf(out, "  %s\n\n", p.dim("run `gokub ai adopt` to refresh "+aiagent.ConventionsFile))
			return nil
		}
		if !confirm(reader, out, "Re-survey the repository now?") {
			fmt.Fprintln(out)
			return nil
		}
	}
	return adopt(root, f, out)
}

func runAIAdopt(args []string, in io.Reader, out io.Writer) error {
	own, passthrough := splitPassthrough(args)
	f := newAIFlags("ai adopt")
	status := f.set.Bool("check", false, "report whether the recorded conventions are still current")
	if err := f.set.Parse(own); err != nil {
		return err
	}
	target := *f.path
	if f.set.NArg() == 1 {
		target = f.set.Arg(0)
	} else if f.set.NArg() > 1 {
		return fmt.Errorf("usage: gokub ai adopt [path] [flags]")
	}
	root, err := aiRoot(target)
	if err != nil {
		return err
	}
	if *status {
		return reportFreshness(root, out)
	}
	if _, err := aiagent.Locate(); err != nil {
		return err
	}
	if err := prepareAI(root, *f.skipSkills, out); err != nil {
		return err
	}
	p := newPalette()
	if aiagent.HasConventions(root) && !*f.yes && !*f.apply {
		state, reason := aiagent.Freshness(root)
		fmt.Fprintf(out, "%s %s %s\n", p.dim("conventions"), p.silver(string(state)), p.dim(reason))
		if !confirm(bufio.NewReader(in), out, "Survey the project again and overwrite it?") {
			return nil
		}
	}
	f.set.Parse(nil)
	return adoptWith(root, f, passthrough, out)
}

func adopt(root string, f aiFlags, out io.Writer) error {
	return adoptWith(root, f, nil, out)
}

func adoptWith(root string, f aiFlags, passthrough []string, out io.Writer) error {
	p := newPalette()
	fmt.Fprintf(out, "%s %s\n\n", p.cyan("surveying"), p.silver(root))
	err := aiagent.Run(context.Background(), aiagent.Options{
		Root:           root,
		Prompt:         aiagent.AdoptPrompt(),
		SystemPrompt:   aiagent.BuildRules(root),
		PermissionMode: "acceptEdits",
		Model:          *f.model,
		AllowedTools:   aiagent.AdoptAllowedTools,
		Raw:            *f.raw,
		DryRun:         *f.dryRun,
		Passthrough:    passthrough,
	}, out, os.Stderr)
	if err != nil || *f.dryRun {
		return err
	}
	if !aiagent.HasConventions(root) {
		return fmt.Errorf("the survey finished without writing %s — rerun with --raw to see why", aiagent.ConventionsFile)
	}
	if err := aiagent.WriteSnapshot(root); err != nil {
		return fmt.Errorf("record %s: %w", aiagent.SnapshotFile, err)
	}
	success(out, "recorded %s", aiagent.ConventionsFile)
	fmt.Fprintf(out, "  %s %s\n\n", p.dim("next"), p.amber("gokub ai \"add an orders resource\""))
	return nil
}

func reportFreshness(root string, out io.Writer) error {
	p := newPalette()
	state, reason := aiagent.Freshness(root)
	label := p.ok(string(state))
	if state != aiagent.StateFresh {
		label = p.fail(string(state))
	}
	fmt.Fprintf(out, "  %s %s\n", label, p.dim(reason))
	if state == aiagent.StateFresh {
		return nil
	}
	return fmt.Errorf("%s is %s", aiagent.ConventionsFile, state)
}

func runAIRules(args []string, out io.Writer) error {
	f := newAIFlags("ai rules")
	if err := f.set.Parse(args); err != nil {
		return err
	}
	root, err := aiRoot(*f.path)
	if err != nil {
		return err
	}
	fmt.Fprint(out, aiagent.BuildRules(root))
	return nil
}

// runAIChecks shows the verification suite GOKUB derived from this project, and
// optionally runs it — the same suite `gokub ai` runs after a change.
func runAIChecks(args []string, out io.Writer) error {
	f := newAIFlags("ai checks")
	run := f.set.Bool("run", false, "run the detected checks now")
	if err := f.set.Parse(args); err != nil {
		return err
	}
	root, err := aiRoot(*f.path)
	if err != nil {
		return err
	}
	p := newPalette()
	checks := aiagent.DetectChecks(root)
	if len(checks) == 0 {
		fmt.Fprintf(out, "  %s\n", p.dim("no verification checks detected for this project"))
		return nil
	}
	if !*run {
		for _, check := range checks {
			fmt.Fprintf(out, "  %s  %s\n", p.amber(check.Command()), p.dim("from "+check.Reason))
		}
		return nil
	}
	results := aiagent.Verify(context.Background(), root, checks)
	for _, result := range results {
		mark := p.ok("pass")
		if !result.OK {
			mark = p.fail("fail")
		}
		fmt.Fprintf(out, "  %s %s\n", mark, p.dim(result.Command()))
	}
	if failed := aiagent.Failures(results); len(failed) > 0 {
		for _, result := range failed {
			fmt.Fprintf(out, "\n%s\n%s\n", p.silver("$ "+result.Command()), failureDetail(result))
		}
		return fmt.Errorf("verification failed: %s", strings.Join(failedNames(failed), ", "))
	}
	success(out, "checks passed")
	return nil
}

// prepareAI makes sure the project carries a manifest and the GOKUB skills
// before the agent starts, so the rules it is handed are backed by files it can
// actually open.
func prepareAI(root string, skipSkills bool, out io.Writer) error {
	p := newPalette()
	if _, err := manifest.Read(filepath.Join(root, manifest.FileName)); err != nil {
		fmt.Fprintf(out, "%s %s\n", p.dim("note"), p.silver("no "+manifest.FileName+" — run `gokub init` to record the stack"))
	}
	if skipSkills {
		return nil
	}
	if _, err := agentskills.Install(root, "claude", false); err != nil {
		return fmt.Errorf("install agent skills: %w", err)
	}
	return nil
}

func aiRoot(path string) (string, error) {
	root, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("open project: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("project path %s is not a directory", root)
	}
	return root, nil
}

// aiInteractive reports whether GOKUB may ask follow-up questions: only when
// input is a real terminal, never when it is a pipe, a script, or an agent.
func aiInteractive(in io.Reader) bool {
	file, ok := in.(*os.File)
	return ok && terminalAvailable(file)
}

func confirm(reader *bufio.Reader, out io.Writer, question string) bool {
	answer := strings.ToLower(strings.TrimSpace(promptReader(reader, out, question+" [y/N]", "n")))
	return answer == "y" || answer == "yes"
}

func failureDetail(result aiagent.CheckResult) string {
	if detail := strings.TrimSpace(result.Output); detail != "" {
		return detail
	}
	if result.Err != nil {
		return result.Err.Error()
	}
	return "failed without output"
}

func failedNames(failed []aiagent.CheckResult) []string {
	names := make([]string, len(failed))
	for i, result := range failed {
		names[i] = result.Name
	}
	return names
}
