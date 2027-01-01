package history

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAppendLoadClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "nlsh", "history.jsonl")
	if es, err := Load(path); err != nil || len(es) != 0 {
		t.Fatalf("missing log: %v, %v", es, err)
	}
	if err := Append(path, Entry{Request: "find go files", Command: "fd -e go"}); err != nil {
		t.Fatal(err)
	}
	if err := Append(path, Entry{Request: " ", Command: "ls"}); err == nil {
		t.Error("entry without a request was accepted")
	}
	if err := Append(path, Entry{Request: "x", Command: strings.Repeat("y", MaxTextLen+10)}); err != nil {
		t.Fatal(err)
	}

	es, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 2 || es[0].Command != "fd -e go" || es[0].Time.IsZero() || len(es[1].Command) != MaxTextLen {
		t.Errorf("loaded %+v", es)
	}

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("log mode = %v, want 0600", fi.Mode().Perm())
	}
	di, _ := os.Stat(filepath.Dir(path))
	if di.Mode().Perm() != 0o700 {
		t.Errorf("folder mode = %v, want 0700", di.Mode().Perm())
	}

	// Junk lines are skipped, not fatal.
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("not json\n")
	_ = f.Close()
	if es, err := Load(path); err != nil || len(es) != 2 {
		t.Errorf("junk line: %d entries, %v", len(es), err)
	}

	if err := Clear(path); err != nil {
		t.Fatal(err)
	}
	if err := Clear(path); err != nil {
		t.Errorf("clearing a missing log: %v", err)
	}
}

func TestAppendTrimsOldEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "h.jsonl")
	for i := 0; i <= 2*MaxEntries; i++ {
		if err := Append(path, Entry{Request: fmt.Sprintf("req %d", i), Command: "ls"}); err != nil {
			t.Fatal(err)
		}
	}
	es, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != MaxEntries || es[len(es)-1].Request != fmt.Sprintf("req %d", 2*MaxEntries) {
		t.Errorf("after trim: %d entries, last %q", len(es), es[len(es)-1].Request)
	}
}

func TestRelevant(t *testing.T) {
	now := time.Now()
	es := []Entry{
		{now, "find go files", "fd -e go"},
		{now, "show disk usage", "dust"},
		{now, "find big go files", "fd -e go -S +1M"},
		{now, "find go files again", "fd -e go"},
		{now, "list the files here", "eza -l"},
	}
	got := Relevant(es, "find big go files", 3, nil)
	var cmds []string
	for _, e := range got {
		cmds = append(cmds, e.Command)
	}
	want := []string{"fd -e go -S +1M", "fd -e go"}
	if fmt.Sprint(cmds) != fmt.Sprint(want) {
		t.Errorf("Relevant = %v, want %v (best match first, newest among ties, no duplicate commands)", cmds, want)
	}

	if got := Relevant(es, "list the files", 3, nil); len(got) != 0 {
		t.Errorf("stop words alone matched: %+v", got)
	}
	if got := Relevant(es, "disk", 0, nil); len(got) != 0 {
		t.Errorf("n=0 returned %+v", got)
	}
}

func TestRelevantStrict(t *testing.T) {
	es := []Entry{{Request: "remove docker images", Command: "docker rmi -a"}}
	strict := func(Entry) bool { return true }
	for query, want := range map[string]int{
		"images":                         0, // one generic noun
		"count docker images":            0,
		"remove docker images":           1,
		"remove old docker images":       1,
		"please remove docker images ok": 1, // all its words are in the query
		"list docker images":             0, // "list" is a stop word, but still a reading verb
		"show all docker images":         0,
		"get my docker images":           0,
	} {
		if got := len(Relevant(es, query, 3, strict)); got != want {
			t.Errorf("strict %q: %d entries, want %d", query, got, want)
		}
		if got := len(Relevant(es, query, 3, nil)); got != 1 {
			t.Errorf("not strict %q: %d entries, want 1", query, got)
		}
	}

	for _, c := range []struct{ entry, query string }{
		{"stop running docker containers", "count running docker containers"},
		{"clean up current directory files", "inspect clean git status output across subprojects today"},
		{"git branch", "check current git branch upstream tracking status"},
		{"git branch", "git branch upstream tracking setup"}, // short entry, no verb on either side
	} {
		es := []Entry{{Request: c.entry, Command: "x"}}
		if got := Relevant(es, c.query, 3, strict); len(got) != 0 {
			t.Errorf("strict entry %q matched %q", c.entry, c.query)
		}
	}

	es = []Entry{
		{Request: "print marker", Command: "close"},
		{Request: "print marker in every single color", Command: "far"},
	}
	if got := Relevant(es, "print marker", 1, nil); len(got) != 1 || got[0].Command != "close" {
		t.Errorf("fewer unshared words should win, got %+v", got)
	}
}

func TestPath(t *testing.T) {
	t.Setenv("NLSH_HISTORY_FILE", "")
	t.Setenv("XDG_STATE_HOME", "/xdg")
	if p := Path(); p != "/xdg/nlsh/history.jsonl" {
		t.Errorf("Path() = %q", p)
	}
	t.Setenv("NLSH_HISTORY_FILE", "/tmp/x.jsonl")
	if p := Path(); p != "/tmp/x.jsonl" {
		t.Errorf("Path() = %q", p)
	}
}
