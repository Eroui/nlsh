package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Eroui/nlsh/internal/config"
	"github.com/Eroui/nlsh/internal/engine"
	"github.com/Eroui/nlsh/internal/history"
)

func TestWriteDryRun(t *testing.T) {
	home := t.TempDir()
	work := filepath.Join(home, "proj")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "secret_file.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Chdir(work)
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_CONFIG", filepath.Join(home, "missing.json"))
	t.Setenv("NLSH_API_KEY", "")
	t.Setenv("GROQ_API_KEY", "")

	cfg, err := config.Load("groq", "")
	if err != nil {
		t.Fatal(err)
	}
	req := engine.BuildRequest("list files", engine.GatherContext(cfg.SendDirListing))

	var txt bytes.Buffer
	if err := writeDryRun(&txt, cfg, req, cfg.SendDirListing, "text"); err != nil {
		t.Fatal(err)
	}
	out := txt.String()
	if !strings.Contains(out, "POST https://api.groq.com/openai/v1/chat/completions") {
		t.Errorf("missing endpoint in text output:\n%s", out)
	}
	if !strings.Contains(out, "send_dir_listing: false") {
		t.Errorf("missing send_dir_listing in text output:\n%s", out)
	}
	if strings.Contains(out, "secret_file.txt") || strings.Contains(out, "Directory contents") {
		t.Errorf("directory listing leaked for cloud dry-run:\n%s", out)
	}
	if !strings.Contains(out, "~/proj") || strings.Contains(out, home) {
		t.Errorf("expected ~/proj and no full home path in:\n%s", out)
	}

	var js bytes.Buffer
	if err := writeDryRun(&js, cfg, req, cfg.SendDirListing, "json"); err != nil {
		t.Fatal(err)
	}
	var parsed struct {
		Provider       string          `json:"provider"`
		URL            string          `json:"url"`
		SendDirListing bool            `json:"send_dir_listing"`
		Payload        json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(js.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid json dry-run output: %v\n%s", err, js.String())
	}
	if parsed.Provider != "groq" || parsed.SendDirListing || parsed.URL != "https://api.groq.com/openai/v1/chat/completions" || len(parsed.Payload) == 0 {
		t.Errorf("unexpected parsed json: %+v", parsed)
	}

	// Explain dry-run never attaches directory listings even for local providers,
	// and redacts common secret patterns.
	ollamaCfg, err := config.Load("ollama", "")
	if err != nil {
		t.Fatal(err)
	}
	explainReq := engine.BuildExplainRequest(`curl -H "Authorization: Bearer topsecret" https://example.com && rm -rf ./build`, engine.GatherContext(false))
	var expBuf bytes.Buffer
	if err := writeDryRun(&expBuf, ollamaCfg, explainReq, false, "text"); err != nil {
		t.Fatal(err)
	}
	expOut := expBuf.String()
	if !strings.Contains(expOut, "send_dir_listing: false") || strings.Contains(expOut, "secret_file.txt") {
		t.Errorf("explain dry-run leaked directory listing:\n%s", expOut)
	}
	if !strings.Contains(expOut, "Command to explain") || !strings.Contains(expOut, "rm -rf ./build") {
		t.Errorf("explain dry-run missing command payload:\n%s", expOut)
	}
	if strings.Contains(expOut, "topsecret") || !strings.Contains(expOut, "Bearer [REDACTED]") {
		t.Errorf("explain dry-run did not redact Bearer token:\n%s", expOut)
	}
}

func TestParseRunFlagsRefineHistory(t *testing.T) {
	o, err := parseRunFlags("suggest", []string{"--prev-request", "list files", "--prev-command", "ls", "--prev-request", "only go", "--prev-command", "ls *.go", "--", "sort", "by", "size"})
	if err != nil {
		t.Fatal(err)
	}
	h, err := o.history()
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 2 || h[0] != (engine.Turn{Request: "list files", Command: "ls"}) || h[1] != (engine.Turn{Request: "only go", Command: "ls *.go"}) || o.arg != "sort by size" {
		t.Errorf("history = %+v, arg = %q", h, o.arg)
	}

	o, err = parseRunFlags("suggest", []string{"--prev-request", "list files", "--", "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.history(); err == nil {
		t.Error("unpaired --prev-request was accepted")
	}

	if _, err := parseRunFlags("explain", []string{"--prev-request", "x", "--", "ls"}); err == nil {
		t.Error("explain accepted --prev-request")
	}
}

func TestParseRunFlagsFixStatus(t *testing.T) {
	o, err := parseRunFlags("fix", []string{"--status", "127", "--", "gti", "status"})
	if err != nil {
		t.Fatal(err)
	}
	if o.status != 127 || o.arg != "gti status" {
		t.Errorf("status = %d, arg = %q", o.status, o.arg)
	}
	if _, err := parseRunFlags("suggest", []string{"--status", "1", "--", "x"}); err == nil {
		t.Error("suggest accepted --status")
	}
	if err := cmdFix([]string{"--status", "0", "--", "ls"}); err == nil || !strings.Contains(err.Error(), "nothing to fix") {
		t.Errorf("exit status 0: got %v", err)
	}
	if err := cmdFix([]string{"--status", "1"}); err == nil || !strings.Contains(err.Error(), "no previous command") {
		t.Errorf("missing command: got %v", err)
	}
}

func TestRelevantExamples(t *testing.T) {
	entries := []history.Entry{
		{Request: "clean build output", Command: "rm -rf ./build"}, // logged by hand or an old version
		{Request: "remove docker images", Command: "docker rmi old"},
		{Request: "count docker images", Command: "docker images | wc -l"},
	}
	cmds := func(query string) string {
		var out []string
		for _, e := range relevantExamples(entries, query) {
			out = append(out, e.Command)
		}
		return strings.Join(out, ", ")
	}
	for query, want := range map[string]string{
		"clean build output":   "",
		"list docker images":   "docker images | wc -l",
		"remove docker images": "docker rmi old, docker images | wc -l",
	} {
		if got := cmds(query); got != want {
			t.Errorf("examples for %q = %q, want %q", query, got, want)
		}
	}
}

func TestLearnAndHistory(t *testing.T) {
	dir := t.TempDir()
	hist := filepath.Join(dir, "history.jsonl")
	t.Setenv("NLSH_HISTORY_FILE", hist)
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_PROVIDER", "")
	t.Setenv("NLSH_BASE_URL", "")
	t.Setenv("NLSH_CONFIG", filepath.Join(dir, "missing.json"))

	if err := cmdLearn([]string{"--request", "find go files", "--", "fd", "-e", "go"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdLearn([]string{"--request", "clean up", "--", "rm -rf ./build"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdLearn([]string{"--request", "model says no", "--risk", " Danger", "--", "echo rated"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdLearn([]string{"--request", "x", "--risk", "bogus", "--", "ls"}); err == nil {
		t.Error("unknown --risk was accepted")
	}
	if err := cmdLearn([]string{"--request", "call api", "--", "curl -H 'Authorization: Bearer s3cret' x"}); err != nil {
		t.Fatal(err)
	}
	if err := cmdLearn([]string{"--", "ls"}); err == nil {
		t.Error("learn without --request was accepted")
	}
	b, _ := os.ReadFile(hist)
	if !strings.Contains(string(b), "fd -e go") || strings.Contains(string(b), "rm -rf") || strings.Contains(string(b), "echo rated") || strings.Contains(string(b), "s3cret") {
		t.Errorf("history file:\n%s", b)
	}

	cfg, err := config.Load("", "")
	if err != nil {
		t.Fatal(err)
	}
	c := gatherContext(cfg, "find big go files")
	if len(c.Examples) != 1 || c.Examples[0].Command != "fd -e go" {
		t.Errorf("examples = %+v", c.Examples)
	}
	cfg.LearnExamples = false
	if c := gatherContext(cfg, "find big go files"); len(c.Examples) != 0 {
		t.Errorf("examples sent with LearnExamples off: %+v", c.Examples)
	}

	off := filepath.Join(dir, "off.json")
	if err := os.WriteFile(off, []byte(`{"learn": false}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NLSH_CONFIG", off)
	if err := cmdLearn([]string{"--request", "new one", "--", "echo new"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(hist); strings.Contains(string(b), "echo new") {
		t.Error(`learned with "learn": false`)
	}

	if err := cmdHistory([]string{"clear"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(hist); !os.IsNotExist(err) {
		t.Errorf("history not cleared: %v", err)
	}
	if err := cmdHistory([]string{"bogus"}); err == nil {
		t.Error("bogus history subcommand accepted")
	}
}

func TestFixPrintRequestAndBlankHistory(t *testing.T) {
	o, err := parseRunFlags("suggest", []string{"--prev-request", " ", "--prev-command", "ls", "--", "x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.history(); err == nil {
		t.Error("blank --prev-request accepted")
	}
	o, err = parseRunFlags("fix", []string{"--print-request", "--status", "127", "--", "gti", "status"})
	if err != nil || !o.printRequest {
		t.Fatalf("print-request not parsed: %+v %v", o, err)
	}
}

func TestWriteInitZsh(t *testing.T) {
	var buf bytes.Buffer
	if err := writeInit(&buf, []string{"zsh"}); err != nil {
		t.Fatal(err)
	}
	script := buf.String()
	if !strings.Contains(script, `: "${NLSH_BIN:=nlsh}"`) {
		t.Error("init output missing NLSH_BIN default")
	}
	if !strings.Contains(script, "_nlsh_accept_line()") {
		t.Error("init output missing zsh widget function")
	}

	for _, bad := range [][]string{nil, {"bash"}, {"zsh", "extra"}} {
		var tmp bytes.Buffer
		if err := writeInit(&tmp, bad); err == nil {
			t.Errorf("writeInit(%v) succeeded, want error", bad)
		}
	}

	if zsh, err := exec.LookPath("zsh"); err == nil {
		cmd := exec.Command(zsh, "-n")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("zsh -n failed on init output: %v\n%s", err, out)
		}
	}
}

func TestVersionString(t *testing.T) {
	origV, origC, origD := version, commit, date
	defer func() {
		version, commit, date = origV, origC, origD
	}()

	version, commit, date = "dev", "none", "unknown"
	if got := versionString(); !strings.HasPrefix(got, "nlsh ") {
		t.Errorf("versionString() = %q, want nlsh prefix", got)
	}

	version, commit, date = "0.1.0", "abc1234", "2026-12-04T21:00:00Z"
	if got, want := versionString(), "nlsh 0.1.0 (abc1234, 2026-12-04T21:00:00Z)"; got != want {
		t.Errorf("versionString() = %q, want %q", got, want)
	}
}

func TestParseRunFlagsStrictness(t *testing.T) {
	if _, err := parseRunFlags("suggest", []string{"list", "files", "--dry-run"}); err == nil || !strings.Contains(err.Error(), "flag-like") {
		t.Errorf("trailing --dry-run without --: got %v", err)
	}
	o, err := parseRunFlags("suggest", []string{"--dry-run", "--", "list", "--color"})
	if err != nil {
		t.Errorf("-- separator should allow flag-like request text: %v", err)
	} else if o.arg != "list --color" || !o.dryRun {
		t.Errorf("got arg=%q dryRun=%v", o.arg, o.dryRun)
	}
	if _, err := parseRunFlags("suggest", []string{"--help"}); !errors.Is(err, flag.ErrHelp) {
		t.Errorf("--help: got %v, want flag.ErrHelp", err)
	}
	var ue usageError
	if _, err := parseRunFlags("suggest", []string{"--bogus"}); !errors.As(err, &ue) {
		t.Errorf("unknown flag should be a usage error, got %v", err)
	}
	if _, err := parseRunFlags("suggest", []string{"--format", "yaml", "--", "x"}); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Errorf("yaml format: got %v", err)
	}
	if _, err := parseRunFlags("suggest", []string{"--dry-run", "--format=zsh", "--", "x"}); err == nil {
		t.Error("dry-run with zsh format accepted")
	}
	for _, timeout := range []string{"0s", "-1s"} {
		if _, err := parseRunFlags("suggest", []string{"--timeout", timeout, "--dry-run", "--", "x"}); err == nil || !strings.Contains(err.Error(), "--timeout") {
			t.Errorf("non-positive --timeout %s: got %v", timeout, err)
		} else if !errors.As(err, &ue) {
			t.Errorf("non-positive --timeout %s should be usage error: got %v", timeout, err)
		}
	}
	if _, err := parseRunFlags("suggest", []string{"--format=zsh", "--", "x"}); err != nil {
		t.Errorf("zsh format rejected outside dry-run: %v", err)
	}
	o, err = parseRunFlags("suggest", []string{"--prev-request", "--", "--prev-command", "ls", "--", "x"})
	if err != nil || o.arg != "x" || !o.separator {
		t.Errorf("-- as flag value should not count as separator: o=%+v err=%v", o, err)
	}
	if _, err := parseRunFlags("explain", []string{"ls", "-la"}); err == nil || !strings.Contains(err.Error(), "after the command") {
		t.Errorf("explain trailing flag wording: got %v", err)
	}
	if _, err := parseRunFlags("suggest", []string{"foo", "--", "-bar"}); err == nil || !strings.Contains(err.Error(), "-- must come before the request") {
		t.Errorf("late -- wording: got %v", err)
	}
	if _, err := parseRunFlags("explain", []string{"ls", "--", "-la"}); err == nil || !strings.Contains(err.Error(), "-- must come before the command") {
		t.Errorf("late -- explain wording: got %v", err)
	}
	if err := cmdLearn([]string{"--request", "x", "echo", "hi", "--", "-n"}); err == nil || !strings.Contains(err.Error(), "-- must come before the command") {
		t.Errorf("late -- learn wording: got %v", err)
	}
	if err := cmdLearn([]string{"--request", "--", "echo", "hi", "--dry-run"}); err == nil || !strings.Contains(err.Error(), "flag-like") {
		t.Errorf("learn trailing flag with -- as request value: got %v", err)
	}
	if err := cmdLearn([]string{"--request", "x", "echo", "--dry-run"}); err == nil || !strings.Contains(err.Error(), "flag-like") {
		t.Errorf("learn trailing flag: got %v", err)
	}
}

func TestFixStatusValidation(t *testing.T) {
	t.Setenv("NLSH_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_PROVIDER", "")
	t.Setenv("NLSH_API_KEY", "")
	for _, args := range [][]string{
		{"--", "ls"},
		{"--status", "256", "--", "ls"},
		{"--status", "-1", "--", "ls"},
	} {
		if err := cmdFix(args); err == nil {
			t.Errorf("cmdFix(%v) accepted invalid status", args)
		}
	}
	if err := cmdFix([]string{"--status", "255", "--print-request", "--", "ls"}); err != nil {
		t.Errorf("valid --status 255 rejected: %v", err)
	}
	long := strings.Repeat("x", engine.MaxExplainCmdLen+1)
	if err := cmdFix([]string{"--status", "1", "--print-request", "--", long}); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("overlong --print-request: got %v", err)
	}
}

func TestFixPrintRequestLoadsConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_CONFIG", filepath.Join(dir, "missing.json"))
	if err := cmdFix([]string{"--status", "1", "--print-request", "--provider", "bogus", "--", "ls"}); err == nil || !strings.Contains(err.Error(), "unknown provider") {
		t.Errorf("print-request ignored invalid provider: %v", err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NLSH_CONFIG", bad)
	if err := cmdFix([]string{"--status", "1", "--print-request", "--", "ls"}); err == nil {
		t.Error("print-request ignored malformed config")
	}
}

func TestValidationBeforeProvider(t *testing.T) {
	t.Setenv("NLSH_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_API_KEY", "")
	t.Setenv("GROQ_API_KEY", "")
	if err := cmdSuggest([]string{"--provider", "groq", "--", " "}); err == nil || !strings.Contains(err.Error(), "empty request") {
		t.Errorf("empty suggest: got %v", err)
	}
	if err := cmdExplain([]string{"--provider", "groq", "--", " "}); err == nil || !strings.Contains(err.Error(), "empty command") {
		t.Errorf("empty explain: got %v", err)
	}
	if err := cmdFix([]string{"--provider", "groq", "--status", "1", "--", " "}); err == nil || !strings.Contains(err.Error(), "no previous command") {
		t.Errorf("empty fix: got %v", err)
	}
	long := strings.Repeat("x", engine.MaxExplainCmdLen+1)
	if err := cmdExplain([]string{"--provider", "groq", "--", long}); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Errorf("overlong explain live: got %v", err)
	}
}

func TestHasHelpArg(t *testing.T) {
	for _, a := range []string{"-h", "--h", "-help", "--help"} {
		if !hasHelpArg([]string{"set", a}) {
			t.Errorf("hasHelpArg(%q) = false", a)
		}
	}
	for _, a := range []string{"-H", "--HELP", "h", "help", "-"} {
		if hasHelpArg([]string{a}) {
			t.Errorf("hasHelpArg(%q) = true", a)
		}
	}
}

func TestUsageErrors(t *testing.T) {
	t.Setenv("NLSH_CONFIG", filepath.Join(t.TempDir(), "missing.json"))
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	o := runOpts{prevReqs: stringList{"x"}}
	var ue usageError
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"history mismatch", func() error { _, err := o.history(); return err }()},
		{"learn usage", cmdLearn([]string{"--", "ls"})},
		{"history usage", cmdHistory([]string{"bogus"})},
		{"key usage", cmdKey([]string{"bogus"})},
		{"key flag-like provider", cmdKey([]string{"set", "--bogus"})},
		{"init usage", writeInit(&bytes.Buffer{}, []string{"bash"})},
	} {
		if !errors.As(tc.err, &ue) {
			t.Errorf("%s: got %v, want usageError", tc.name, tc.err)
		}
	}
}

func TestCommandArguments(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("NLSH_CONFIG", filepath.Join(dir, "missing.json"))
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"providers", cmdProviders([]string{"extra"})},
		{"config", cmdConfig([]string{"extra"})},
		{"version", cmdVersion([]string{"extra"})},
	} {
		if tc.err == nil {
			t.Errorf("%s accepted extra arguments", tc.name)
		}
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NLSH_CONFIG", bad)
	if err := cmdProviders(nil); err != nil {
		t.Errorf("providers failed on malformed config: %v", err)
	}
}

func TestTypoRouting(t *testing.T) {
	for _, s := range []string{"provider", "sugest", "keys", "fiz", "inti", "expalin"} {
		if !looksLikeCommand(s, true) {
			t.Errorf("%q typo not detected as single word", s)
		}
	}
	for _, s := range []string{"list", "find", "ls"} {
		if looksLikeCommand(s, true) {
			t.Errorf("ordinary word %q flagged as command", s)
		}
	}
	for _, s := range []string{"nix", "helm", "unit"} {
		if looksLikeCommand(s, false) {
			t.Errorf("short command substitution %q flagged in multiword prompt", s)
		}
	}
	for _, s := range []string{"inti", "expalin"} {
		if !looksLikeCommand(s, false) {
			t.Errorf("%q typo not detected in multiword prompt", s)
		}
	}
	for _, s := range []string{"suggest", "explain", "history"} {
		if looksLikeCommand(s, false) {
			t.Errorf("exact command %q flagged in multiword prompt", s)
		}
	}
}

func TestHelperProcess(t *testing.T) {
	if os.Getenv("NLSH_CLI_HELPER") != "1" {
		return
	}
	sep := -1
	for i, a := range os.Args {
		if a == "--" {
			sep = i
			break
		}
	}
	if sep < 0 {
		os.Exit(99)
	}
	os.Args = append([]string{"nlsh"}, os.Args[sep+1:]...)
	main()
	os.Exit(0)
}

func runCLI(t *testing.T, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("NLSH_CONFIG", filepath.Join(home, "missing.json"))
	t.Setenv("NLSH_NO_KEYCHAIN", "1")
	t.Setenv("NLSH_API_KEY", "")
	t.Setenv("GROQ_API_KEY", "")
	t.Setenv("NLSH_PROVIDER", "")
	cmdArgs := append([]string{"-test.run=^TestHelperProcess$", "--"}, args...)
	cmd := exec.Command(os.Args[0], cmdArgs...)
	var out, errBuf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errBuf
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "NLSH_CLI_HELPER=") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env, "NLSH_CLI_HELPER=1")
	err := cmd.Run()
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run %v: %v", args, err)
		}
		code = ee.ExitCode()
	}
	return out.String(), errBuf.String(), code
}

func TestCLIExitCodesAndOutput(t *testing.T) {
	_, stderr, code := runCLI(t, "suggest", "--help")
	if code != 0 {
		t.Errorf("suggest --help exit = %d, want 0", code)
	}
	if !strings.Contains(stderr, "Usage:") || strings.Contains(stderr, "help requested") {
		t.Errorf("suggest --help stderr = %q", stderr)
	}

	_, stderr, code = runCLI(t, "suggest", "--bogus")
	if code != 2 {
		t.Errorf("invalid flag exit = %d, want 2", code)
	}
	if strings.Count(stderr, "nlsh:") != 1 || strings.Count(stderr, "not defined") != 1 {
		t.Errorf("invalid flag should print one error, got %q", stderr)
	}

	_, stderr, code = runCLI(t, "providers", "extra")
	if code != 2 || strings.Count(stderr, "nlsh:") != 1 {
		t.Errorf("providers extra: code=%d stderr=%q", code, stderr)
	}

	_, stderr, code = runCLI(t, "--dry-run", "keys")
	if code != 2 || !strings.Contains(stderr, "unknown command") {
		t.Errorf("single-word keys typo should be rejected as usage error: code=%d stderr=%q", code, stderr)
	}
	for _, args := range [][]string{
		{"--dry-run", "nix", "flake", "check"},
		{"--dry-run", "helm", "list", "releases"},
		{"--dry-run", "unit", "test", "./..."},
		{"--dry-run", "explain how grep works"},
		{"--dry-run", "history of this repo"},
	} {
		if _, stderr, code = runCLI(t, args...); code != 0 {
			t.Errorf("ordinary multiword prompt %v rejected: code=%d stderr=%q", args, code, stderr)
		}
	}
	for _, args := range [][]string{
		{"--dry-run", "explain", "how", "grep", "works"},
		{"--provider", "groq", "--dry-run", "explain", "rm -rf ./build"},
		{"--provider", "ollama", "--dry-run", "init", "zsh"},
	} {
		if _, stderr, code = runCLI(t, args...); code != 2 || !strings.Contains(stderr, "put flags after the subcommand") {
			t.Errorf("flag-first subcommand %v: code=%d stderr=%q", args, code, stderr)
		}
	}
	for _, args := range [][]string{
		{"--dry-run", "inti", "zsh"},
		{"--dry-run", "expalin", "ls"},
	} {
		if _, stderr, code = runCLI(t, args...); code != 2 || !strings.Contains(stderr, "unknown command") {
			t.Errorf("multiword typo %v not rejected: code=%d stderr=%q", args, code, stderr)
		}
	}

	if _, stderr, code = runCLI(t, "--dry-run", "list all files"); code != 0 {
		t.Errorf("quoted multiword prompt rejected: code=%d stderr=%q", code, stderr)
	}
	if _, stderr, code = runCLI(t, "--dry-run", "list"); code != 2 || !strings.Contains(stderr, "single-word") {
		t.Errorf("single-word prompt: code=%d stderr=%q", code, stderr)
	}
	if _, stderr, code = runCLI(t, "--dry-run", "--provider", "ollama", "keys"); code != 2 || !strings.Contains(stderr, "unknown command") {
		t.Errorf("flag-first keys typo: code=%d stderr=%q", code, stderr)
	}
	if _, stderr, code = runCLI(t, "--dry-run", "--format=json", "providers"); code != 2 || !strings.Contains(stderr, "unknown command") {
		t.Errorf("flag-first providers typo: code=%d stderr=%q", code, stderr)
	}
	if _, stderr, code = runCLI(t, "--dry-run", "--", "list"); code != 0 {
		t.Errorf("-- should bypass implicit-request guard: code=%d stderr=%q", code, stderr)
	}

	for _, args := range [][]string{
		{"providers", "--help"},
		{"config", "--help"},
		{"version", "-h"},
		{"history", "--h"},
		{"key", "set", "-help"},
		{"init", "--help"},
	} {
		if _, stderr, code = runCLI(t, args...); code != 0 || !strings.Contains(stderr, "Usage:") {
			t.Errorf("%v help: code=%d stderr=%q", args, code, stderr)
		}
	}
	for _, args := range [][]string{
		{"learn"},
		{"history", "bogus"},
		{"key", "bogus"},
		{"init", "bash"},
		{"suggest", "--prev-request", "x", "--", "y"},
	} {
		if _, stderr, code = runCLI(t, args...); code != 2 || strings.Count(stderr, "nlsh:") != 1 {
			t.Errorf("%v usage error: code=%d stderr=%q", args, code, stderr)
		}
	}
}
