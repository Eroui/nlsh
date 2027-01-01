package main

import (
	"bytes"
	"encoding/json"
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
