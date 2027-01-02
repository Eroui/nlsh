// Command nlsh turns plain English into a shell command suggestion, or
// explains an existing shell command.
//
//	nlsh suggest -- list the 5 biggest files here
//	nlsh explain -- rm -rf ./build
//	nlsh providers
//	nlsh config
//	nlsh key set groq
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Eroui/nlsh/internal/config"
	"github.com/Eroui/nlsh/internal/engine"
	"github.com/Eroui/nlsh/internal/history"
	"github.com/Eroui/nlsh/internal/provider"
	"github.com/Eroui/nlsh/shell"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// usageError marks errors caused by invalid CLI input, which exit with status 2.
type usageError struct{ err error }

func (e usageError) Error() string { return e.err.Error() }
func (e usageError) Unwrap() error { return e.err }

func usagef(format string, a ...any) error {
	return usageError{fmt.Errorf(format, a...)}
}

func hasHelpArg(args []string) bool {
	for _, a := range args {
		switch a {
		case "-h", "--h", "-help", "--help":
			return true
		}
	}
	return false
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "suggest", "s":
		err = cmdSuggest(os.Args[2:])
	case "explain", "e":
		err = cmdExplain(os.Args[2:])
	case "fix":
		err = cmdFix(os.Args[2:])
	case "learn":
		err = cmdLearn(os.Args[2:])
	case "history":
		err = cmdHistory(os.Args[2:])
	case "init":
		err = cmdInit(os.Args[2:])
	case "providers":
		err = cmdProviders(os.Args[2:])
	case "config":
		err = cmdConfig(os.Args[2:])
	case "key":
		err = cmdKey(os.Args[2:])
	case "version", "-v", "--version":
		err = cmdVersion(os.Args[2:])
	case "-h", "--help", "help":
		usage()
	default:
		err = cmdImplicitSuggest(os.Args[1:])
	}
	if err == nil {
		return
	}
	if errors.Is(err, flag.ErrHelp) {
		usage()
		os.Exit(0)
	}
	fmt.Fprintln(os.Stderr, "nlsh:", engine.SanitizeDisplay(err.Error(), 300))
	var ue usageError
	if errors.As(err, &ue) {
		os.Exit(2)
	}
	os.Exit(1)
}

var cmds = []string{"suggest", "explain", "fix", "learn", "history", "init", "providers", "config", "key", "version", "help"}

func isSubcommand(s string) bool {
	s = strings.ToLower(s)
	if s == "s" || s == "e" {
		return true
	}
	for _, c := range cmds {
		if s == c {
			return true
		}
	}
	return false
}

// looksLikeCommand reports whether s is close to a known subcommand. Short
// names are only fuzzy-matched for single-word invocations (or a direct
// adjacent swap in multiword input) so ordinary prompts like "nix flake"
// aren't mistaken for command typos.
func looksLikeCommand(s string, singleWord bool) bool {
	s = strings.ToLower(s)
	for _, c := range cmds {
		d := editDistance(s, c)
		if len(c) <= 4 {
			if singleWord && d <= 1 || !singleWord && isSwap(s, c) {
				return true
			}
			continue
		}
		if d <= 1 && (singleWord || s != c) {
			return true
		}
	}
	return false
}

// isSwap reports whether a and b differ by one adjacent transposition.
func isSwap(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if i+1 >= len(a) {
		return false
	}
	return a[i] == b[i+1] && a[i+1] == b[i] && a[i+2:] == b[i+2:]
}

// editDistance is optimal string alignment distance, where an adjacent
// transposition counts as one edit.
func editDistance(a, b string) int {
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(a)][len(b)]
}

func usage() {
	fmt.Fprint(os.Stderr, `nlsh: plain English -> shell command

Usage:
  nlsh suggest [--provider P] [--model M] [--format text|json|zsh] [--dry-run]
               [--prev-request R --prev-command C ...] -- <request>
  nlsh fix --status N [--provider P] [--model M] [--format text|json|zsh] [--dry-run] -- <failed command>
  nlsh explain [--provider P] [--model M] [--format text|json|zsh] [--dry-run] -- <command>
  nlsh learn --request R [--risk safe|caution|danger] -- <command>   record an accepted suggestion (used by the zsh widget)
  nlsh history [clear]    show or delete the local log of accepted suggestions
  nlsh init zsh           print the zsh integration script for eval "$(nlsh init zsh)"
  nlsh providers          list built-in providers
  nlsh config             show effective settings
  nlsh key set <provider> store an API key in the macOS Keychain
  nlsh key delete <provider>
  nlsh version            print the version

In zsh (after eval "$(nlsh init zsh)" or sourcing shell/nlsh.zsh): type "? <request>" or "?? <command>" and press Enter, or press Ctrl+X ? on any typed line.
While a suggestion is shown, type "? <change>" and press Enter to refine it.
After a command fails, type "? fix" and press Enter to get a corrected one.
`)
}

type runOpts struct {
	provider string
	model    string
	format   string
	timeout  time.Duration
	dryRun   bool
	arg      string
	prevReqs stringList // earlier requests, oldest first (suggest only)
	prevCmds stringList // commands suggested for prevReqs, same order
	status   int        // exit status of the failed command (fix only)
	// statusSet records whether --status was explicitly given.
	statusSet bool
	// separator records whether -- ended flag parsing.
	separator bool
	// argCount is the number of positional arguments after flag parsing.
	argCount int
	// printRequest prints the fix request text and exits (fix only).
	printRequest bool
}

// stringList is a flag that can be given more than once.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ", ") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// history pairs up --prev-request and --prev-command into refine turns.
func (o runOpts) history() ([]engine.Turn, error) {
	if len(o.prevReqs) != len(o.prevCmds) {
		return nil, usagef("--prev-request and --prev-command must be given the same number of times (got %d and %d)", len(o.prevReqs), len(o.prevCmds))
	}
	var h []engine.Turn
	for i := range o.prevReqs {
		if strings.TrimSpace(o.prevReqs[i]) == "" || strings.TrimSpace(o.prevCmds[i]) == "" {
			return nil, usagef("--prev-request and --prev-command must not be empty")
		}
		h = append(h, engine.Turn{Request: o.prevReqs[i], Command: o.prevCmds[i]})
	}
	return h, nil
}

func parseRunFlags(name string, args []string) (runOpts, error) {
	var o runOpts
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&o.provider, "provider", "", "provider name (default from config, else ollama)")
	fs.StringVar(&o.model, "model", "", "model name override")
	fs.StringVar(&o.format, "format", "text", "output: text, json or zsh")
	fs.DurationVar(&o.timeout, "timeout", 45*time.Second, "request timeout")
	fs.BoolVar(&o.dryRun, "dry-run", false, "print the exact request payload without calling the provider")
	if name == "fix" {
		fs.IntVar(&o.status, "status", 0, "exit status of the failed command (required, non-zero)")
		fs.BoolVar(&o.printRequest, "print-request", false, "print the request text that would be sent, without calling the provider")
	}
	if name == "suggest" {
		fs.Var(&o.prevReqs, "prev-request", "an earlier request to refine (repeatable, oldest first)")
		fs.Var(&o.prevCmds, "prev-command", "the command suggested for the matching --prev-request (repeatable)")
	}
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return o, err
		}
		return o, usageError{err}
	}
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "status" {
			o.statusSet = true
		}
	})
	o.separator = separatorUsed(fs, args)
	if !o.separator {
		noun := "request"
		if name == "explain" || name == "fix" {
			noun = "command"
		}
		for _, a := range fs.Args() {
			if a == "--" {
				return o, usagef("-- must come before the %s; it only ends flag parsing before positional arguments", noun)
			}
			if len(a) > 1 && strings.HasPrefix(a, "-") {
				return o, usagef("flag-like argument %q after the %s; put flags before the %s or use --", a, noun, noun)
			}
		}
	}
	switch o.format {
	case "text", "json", "zsh":
	default:
		return o, usagef("unsupported --format %q (use text, json or zsh)", o.format)
	}
	if o.dryRun && o.format == "zsh" {
		return o, usagef("--format=zsh is not supported with --dry-run")
	}
	if o.timeout <= 0 {
		return o, usagef("invalid --timeout %v (must be greater than 0)", o.timeout)
	}
	o.arg = strings.Join(fs.Args(), " ")
	o.argCount = len(fs.Args())
	return o, nil
}

// separatorUsed reports whether -- was consumed by flag parsing as the
// end-of-flags marker, ignoring -- when it is a flag's value.
func separatorUsed(fs *flag.FlagSet, args []string) bool {
	consumed := args[:len(args)-len(fs.Args())]
	for i := 0; i < len(consumed); i++ {
		a := consumed[i]
		if a == "--" {
			return true
		}
		if a == "-" || !strings.HasPrefix(a, "-") {
			continue
		}
		name := strings.TrimLeft(a, "-")
		if strings.Contains(name, "=") {
			continue
		}
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && bf.IsBoolFlag() {
			continue
		}
		i++
	}
	return false
}

// cmdImplicitSuggest handles top-level input that wasn't an explicit
// subcommand. It parses flags first so quoted multiword prompts and flag-first
// invocations are judged by the actual request text, not the raw argument count.
func cmdImplicitSuggest(args []string) error {
	o, err := parseRunFlags("suggest", args)
	if err != nil {
		return err
	}
	if !o.separator {
		words := strings.Fields(o.arg)
		if len(args) > o.argCount && o.argCount > 1 && len(words) > 0 && isSubcommand(words[0]) {
			return usagef("put flags after the subcommand %q: nlsh %s [flags] ...", words[0], words[0])
		}
		if len(words) > 0 && looksLikeCommand(words[0], len(words) == 1) {
			return usagef("unknown command %q; use a subcommand or: nlsh suggest -- %s", words[0], strings.Join(words, " "))
		}
		if len(words) == 1 {
			return usagef("single-word request needs explicit suggest: nlsh suggest -- %s", words[0])
		}
	}
	return runSuggest(o)
}

func cmdSuggest(args []string) error {
	o, err := parseRunFlags("suggest", args)
	if err != nil {
		return err
	}
	return runSuggest(o)
}

func runSuggest(o runOpts) error {
	turns, err := o.history()
	if err != nil {
		return err
	}
	q := strings.TrimSpace(o.arg)
	if q == "" {
		return usagef("empty request")
	}
	cfg, err := config.Load(o.provider, o.model)
	if err != nil {
		return err
	}
	if o.dryRun {
		req := engine.BuildRefineRequest(turns, q, gatherContext(cfg, historyQuery(turns, q)))
		return writeDryRun(os.Stdout, cfg, req, cfg.SendDirListing, o.format)
	}
	p, err := provider.New(cfg.ProviderName, cfg.Settings)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
	defer cancel()

	s, err := engine.Refine(ctx, p, turns, q, gatherContext(cfg, historyQuery(turns, q)))
	if err != nil {
		return err
	}

	return writeSuggestion(s, o.format)
}

func writeSuggestion(s engine.Suggestion, format string) error {
	switch format {
	case "json":
		return json.NewEncoder(os.Stdout).Encode(s)
	case "zsh":
		// Defence in depth: engine.Suggest already rejects NULs and normalises Risk.
		if strings.ContainsRune(s.Command+s.Explanation+s.Risk, 0) {
			return fmt.Errorf("suggestion contains NUL byte")
		}
		if s.Risk != engine.RiskSafe && s.Risk != engine.RiskCaution && s.Risk != engine.RiskDanger {
			return fmt.Errorf("unexpected risk level %q", s.Risk)
		}
		// NUL-separated so commands containing newlines or quotes survive.
		fmt.Printf("%s\x00%s\x00%s", s.Command, s.Explanation, s.Risk)
	default:
		if s.Command == "" {
			fmt.Fprintln(os.Stderr, s.Explanation)
			return fmt.Errorf("no command suggested")
		}
		fmt.Println(s.Command)
		if s.Explanation != "" {
			fmt.Fprintf(os.Stderr, "# %s [%s]\n", s.Explanation, s.Risk)
		}
	}
	return nil
}

func cmdFix(args []string) error {
	o, err := parseRunFlags("fix", args)
	if err != nil {
		return err
	}
	cmd := strings.TrimSpace(o.arg)
	if cmd == "" {
		return usagef("no previous command to fix")
	}
	if !o.statusSet {
		return usagef("missing --status (required, 1-255)")
	}
	if o.status == 0 {
		return usagef("the previous command succeeded (exit status 0), nothing to fix")
	}
	if o.status < 1 || o.status > 255 {
		return usagef("invalid --status %d (must be 1-255)", o.status)
	}
	if n := utf8.RuneCountInString(cmd); n > engine.MaxExplainCmdLen {
		return usagef("command too long to fix (%d characters, max %d)", n, engine.MaxExplainCmdLen)
	}
	cfg, err := config.Load(o.provider, o.model)
	if err != nil {
		return err
	}
	if o.printRequest {
		fmt.Print(engine.FixQuery(cmd, o.status))
		return nil
	}
	if o.dryRun {
		req := engine.BuildRequest(engine.FixQuery(cmd, o.status), gatherContext(cfg, ""))
		return writeDryRun(os.Stdout, cfg, req, cfg.SendDirListing, o.format)
	}
	p, err := provider.New(cfg.ProviderName, cfg.Settings)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
	defer cancel()

	s, err := engine.Fix(ctx, p, cmd, o.status, gatherContext(cfg, ""))
	if err != nil {
		return err
	}
	return writeSuggestion(s, o.format)
}

func cmdExplain(args []string) error {
	o, err := parseRunFlags("explain", args)
	if err != nil {
		return err
	}
	c := strings.TrimSpace(o.arg)
	if c == "" {
		return usagef("empty command")
	}
	if n := utf8.RuneCountInString(c); n > engine.MaxExplainCmdLen {
		return usagef("command too long to explain (%d characters, max %d)", n, engine.MaxExplainCmdLen)
	}
	cfg, err := config.Load(o.provider, o.model)
	if err != nil {
		return err
	}
	if o.dryRun {
		req := engine.BuildExplainRequest(c, engine.GatherContext(false))
		return writeDryRun(os.Stdout, cfg, req, false, o.format)
	}
	p, err := provider.New(cfg.ProviderName, cfg.Settings)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
	defer cancel()

	e, err := engine.Explain(ctx, p, c, engine.GatherContext(false))
	if err != nil {
		return err
	}

	switch o.format {
	case "json":
		return json.NewEncoder(os.Stdout).Encode(e)
	case "zsh":
		// Defence in depth: engine.Explain already sanitises Explanation and normalises Risk.
		if strings.ContainsRune(e.Explanation+e.Risk, 0) {
			return fmt.Errorf("explanation contains NUL byte")
		}
		if e.Risk != engine.RiskSafe && e.Risk != engine.RiskCaution && e.Risk != engine.RiskDanger {
			return fmt.Errorf("unexpected risk level %q", e.Risk)
		}
		fmt.Printf("%s\x00%s", e.Explanation, e.Risk)
	default:
		fmt.Printf("[%s] %s\n", e.Risk, e.Explanation)
	}
	return nil
}

// gatherContext collects the context for suggest and fix requests, adding
// the installed-tools list unless it is turned off in the config, and past
// accepted suggestions relevant to query when learning is on for this
// provider (pass "" for none).
func gatherContext(cfg config.Resolved, query string) engine.Context {
	c := engine.GatherContext(cfg.SendDirListing)
	if cfg.SendToolList {
		c.Tools, c.NoTools = engine.DetectTools()
	}
	if cfg.LearnExamples && query != "" {
		// A missing or unreadable log just means no examples.
		entries, _ := history.Load(history.Path())
		for _, e := range relevantExamples(entries, query) {
			c.Examples = append(c.Examples, engine.Example{Request: e.Request, Command: e.Command})
		}
	}
	return c
}

// relevantExamples picks the logged entries to show the model. Entries that
// are dangerous by the current rules are left out even if they are in the log
// (from an older version or an edit), and ones that can change something need
// a closer match than read-only ones.
func relevantExamples(entries []history.Entry, query string) []history.Entry {
	kept := make([]history.Entry, 0, len(entries))
	for _, e := range entries {
		if engine.LocalRisk(e.Command) != engine.RiskDanger {
			kept = append(kept, e)
		}
	}
	return history.Relevant(kept, query, history.DefaultExamples, func(e history.Entry) bool {
		return engine.LocalRisk(e.Command) != engine.RiskSafe
	})
}

// historyQuery is the text past requests are matched against: the first
// request of a refine chain plus the newest request.
func historyQuery(h []engine.Turn, q string) string {
	if len(h) > 0 {
		return h[0].Request + " " + q
	}
	return q
}

func writeDryRun(w io.Writer, cfg config.Resolved, req provider.Request, sendDirListing bool, format string) error {
	endpoint, rawBody, err := provider.BuildPayload(cfg.ProviderName, cfg.Settings, req)
	if err != nil {
		return err
	}
	if format == "json" {
		out := struct {
			Provider       string          `json:"provider"`
			URL            string          `json:"url"`
			SendDirListing bool            `json:"send_dir_listing"`
			Payload        json.RawMessage `json:"payload"`
		}{
			Provider:       cfg.ProviderName,
			URL:            endpoint,
			SendDirListing: sendDirListing,
			Payload:        json.RawMessage(rawBody),
		}
		return json.NewEncoder(w).Encode(out)
	}
	body := rawBody
	var pretty bytes.Buffer
	if json.Indent(&pretty, rawBody, "", "  ") == nil {
		body = pretty.Bytes()
	}
	_, err = fmt.Fprintf(w, "POST %s\nprovider: %s  send_dir_listing: %v\n\n%s\n",
		endpoint, cfg.ProviderName, sendDirListing, body)
	return err
}

func cmdProviders(args []string) error {
	if hasHelpArg(args) {
		return flag.ErrHelp
	}
	if len(args) != 0 {
		return usagef("usage: nlsh providers")
	}
	cfg, err := config.Load("", "")
	cur := ""
	if err != nil {
		fmt.Fprintln(os.Stderr, "nlsh: warning:", engine.SanitizeDisplay(err.Error(), 300))
	} else {
		cur = cfg.ProviderName
	}
	for _, n := range provider.PresetNames() {
		p := provider.Presets[n]
		mark := " "
		if n == cur {
			mark = "*"
		}
		key := "no key needed"
		if p.NeedKey {
			key = "key: " + p.KeyEnv
		}
		fmt.Printf("%s %-11s %-40s %s\n  %s\n", mark, n, p.Model, key, p.Description)
	}
	return nil
}

func cmdVersion(args []string) error {
	if hasHelpArg(args) {
		return flag.ErrHelp
	}
	if len(args) != 0 {
		return usagef("usage: nlsh version")
	}
	fmt.Println(versionString())
	return nil
}

func cmdConfig(args []string) error {
	if hasHelpArg(args) {
		return flag.ErrHelp
	}
	if len(args) != 0 {
		return usagef("usage: nlsh config")
	}
	cfg, err := config.Load("", "")
	if err != nil {
		return err
	}
	key := "not set"
	if cfg.Settings.APIKey != "" {
		key = "set"
	} else if cfg.Settings.KeyHint != "" {
		key = "not set (" + cfg.Settings.KeyHint + ")"
	}
	fmt.Printf("config file:      %s\nprovider:         %s\nmodel:            %s\nbase url:         %s\napi key:          %s\nsend dir listing: %v\nsend tool list:   %v\nlearn:            log %v, send examples %v (%s)\n",
		cfg.Path, cfg.ProviderName, cfg.Settings.Model, cfg.Settings.BaseURL, key, cfg.SendDirListing, cfg.SendToolList,
		onOff(cfg.LearnLog), onOff(cfg.LearnExamples), history.Path())
	return nil
}

func cmdLearn(args []string) error {
	fs := flag.NewFlagSet("learn", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	request := fs.String("request", "", "the request the command was suggested for")
	risk := fs.String("risk", "", "how the suggestion was rated: safe, caution or danger")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return err
		}
		return usageError{err}
	}
	if !separatorUsed(fs, args) {
		for _, a := range fs.Args() {
			if a == "--" {
				return usagef("-- must come before the command; it only ends flag parsing before positional arguments")
			}
			if len(a) > 1 && strings.HasPrefix(a, "-") {
				return usagef("flag-like argument %q after the command; put flags before the command or use --", a)
			}
		}
	}
	level := strings.ToLower(strings.TrimSpace(*risk))
	if level == "" && *risk != "" {
		return usagef("empty --risk")
	}
	switch level {
	case "", engine.RiskSafe, engine.RiskCaution, engine.RiskDanger:
	default:
		return usagef("unexpected risk level %q (want safe, caution or danger)", *risk)
	}
	cmd := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if strings.TrimSpace(*request) == "" || cmd == "" {
		return usagef("usage: nlsh learn --request <request> [--risk <level>] -- <command>")
	}
	cfg, err := config.Load("", "")
	if err != nil {
		return err
	}
	if !cfg.LearnLog {
		return nil
	}
	// Dangerous commands are never kept, so they can't become examples. The
	// model may have rated one dangerous that the local rules don't know.
	if level == engine.RiskDanger || engine.LocalRisk(cmd) == engine.RiskDanger {
		return nil
	}
	return history.Append(history.Path(), history.Entry{
		Request: engine.MaskSecrets(*request),
		Command: engine.MaskSecrets(cmd),
	})
}

func cmdHistory(args []string) error {
	if hasHelpArg(args) {
		return flag.ErrHelp
	}
	path := history.Path()
	switch {
	case len(args) == 1 && args[0] == "clear":
		if err := history.Clear(path); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "nlsh: cleared", path)
		return nil
	case len(args) != 0:
		return usagef("usage: nlsh history [clear]")
	}
	entries, err := history.Load(path)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "# %s (%d entries)\n", path, len(entries))
	for _, e := range entries {
		fmt.Printf("%s  %s\n    %s\n", e.Time.Local().Format("2006-01-02 15:04"),
			engine.SanitizeDisplay(e.Request, 200), engine.SanitizeDisplay(e.Command, 300))
	}
	return nil
}

func cmdKey(args []string) error {
	if hasHelpArg(args) {
		return flag.ErrHelp
	}
	if len(args) != 2 || (args[0] != "set" && args[0] != "delete") || strings.HasPrefix(args[1], "-") {
		return usagef("usage: nlsh key set|delete <provider>")
	}
	var c *exec.Cmd
	if args[0] == "set" {
		// `-w` as the last argument makes `security` prompt for the secret,
		// so it never appears in shell history or the process list.
		fmt.Fprintf(os.Stderr, "Paste the %s API key at the prompt (input is hidden).\n", args[1])
		c = exec.Command("security", "add-generic-password", "-U", "-s", config.KeychainService, "-a", args[1], "-w")
	} else {
		c = exec.Command("security", "delete-generic-password", "-s", config.KeychainService, "-a", args[1])
	}
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stderr, os.Stderr
	return c.Run()
}

func versionString() string {
	v := version
	if v == "dev" {
		if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
			v = info.Main.Version
		}
	}
	if commit != "none" && date != "unknown" {
		return fmt.Sprintf("nlsh %s (%s, %s)", v, commit, date)
	}
	return "nlsh " + v
}

func writeInit(w io.Writer, args []string) error {
	if len(args) != 1 || args[0] != "zsh" {
		return usagef("usage: nlsh init zsh (only zsh is currently supported)")
	}
	_, err := fmt.Fprintf(w, "# Generated by: nlsh init zsh\n: \"${NLSH_BIN:=nlsh}\"\n%s", shell.ZshScript)
	return err
}

func cmdInit(args []string) error {
	if hasHelpArg(args) {
		return flag.ErrHelp
	}
	return writeInit(os.Stdout, args)
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}
