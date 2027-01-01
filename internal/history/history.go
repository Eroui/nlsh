// Package history keeps a local log of suggestions the user accepted, and
// picks a few relevant past ones to show the model as examples of the user's
// habits. The log never leaves the machine on its own; only the examples
// chosen for a request are sent, and only when the caller asks for them.
package history

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

const (
	// MaxEntries is how many accepted suggestions are kept; older ones are
	// dropped when the log grows past twice this size.
	MaxEntries = 500
	// MaxTextLen caps the request and command stored in one entry.
	MaxTextLen = 1000
	// DefaultExamples is how many past entries are offered per request.
	DefaultExamples = 3
)

// Entry is one accepted suggestion.
type Entry struct {
	Time    time.Time `json:"time"`
	Request string    `json:"request"`
	Command string    `json:"command"`
}

// Path returns the log location: $NLSH_HISTORY_FILE, else
// $XDG_STATE_HOME/nlsh/history.jsonl, else ~/.local/state/nlsh/history.jsonl.
func Path() string {
	if p := os.Getenv("NLSH_HISTORY_FILE"); p != "" {
		return p
	}
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "nlsh", "history.jsonl")
}

func capText(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > MaxTextLen {
		return string(r[:MaxTextLen])
	}
	return s
}

// Append adds an entry to the log at path, creating it (mode 0600, folder
// 0700) if needed. When the log holds more than 2*MaxEntries lines it is
// rewritten with the newest MaxEntries.
func Append(path string, e Entry) error {
	e.Request, e.Command = capText(e.Request), capText(e.Command)
	if e.Request == "" || e.Command == "" {
		return errors.New("history entry needs a request and a command")
	}
	if e.Time.IsZero() {
		e.Time = time.Now().UTC()
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return trim(path)
}

func trim(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := bytes.Split(bytes.TrimRight(b, "\n"), []byte("\n"))
	if len(lines) <= 2*MaxEntries {
		return nil
	}
	keep := append(bytes.Join(lines[len(lines)-MaxEntries:], []byte("\n")), '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, keep, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load reads the log at path, oldest first. A missing file is an empty log,
// and lines that don't parse are skipped.
func Load(path string) ([]Entry, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []Entry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Request != "" && e.Command != "" {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

// Clear deletes the log at path. A missing log is not an error.
func Clear(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

var stopWords = map[string]bool{
	"the": true, "and": true, "for": true, "all": true, "with": true, "from": true,
	"this": true, "that": true, "here": true, "into": true, "show": true, "list": true,
	"what": true, "which": true, "are": true, "how": true, "get": true, "give": true,
	"current": true, "folder": true, "directory": true, "file": true, "files": true,
	"to": true, "in": true, "of": true, "on": true, "it": true, "is": true, "me": true,
	"my": true, "an": true, "by": true, "at": true, "or": true, "as": true, "be": true,
	"do": true, "up": true,
}

func words(s string) map[string]bool {
	out := map[string]bool{}
	for w := range tokens(s) {
		// Two letters is enough for names like go, js or py.
		if len([]rune(w)) >= 2 && !stopWords[w] {
			out[w] = true
		}
	}
	return out
}

var (
	readVerbs = verbSet("list show get count inspect view check describe status print find display")
	editVerbs = verbSet(`remove delete drop kill stop prune clean clear wipe reset uninstall destroy
		truncate overwrite start restart install create move rename revert push`)
)

func verbSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

func tokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		out[w] = true
	}
	return out
}

// sameAction reports whether a state-changing entry asks for what query asks:
// every changing verb of the entry is in query, and every reading verb of
// query is in the entry.
func sameAction(entry, query string) bool {
	e, q := tokens(entry), tokens(query)
	for w := range e {
		if editVerbs[w] && !q[w] {
			return false
		}
	}
	for w := range q {
		if readVerbs[w] && !e[w] {
			return false
		}
	}
	return true
}

// Relevant picks up to n entries whose requests share the most words with
// query, skipping duplicate commands and entries with nothing in common. Among
// equal scores the one with fewer unshared words wins, then the newest.
//
// Entries for which strict (optional) returns true change something, so they
// need a request that asks for the same kind of thing: most words shared, and
// no reading or changing verb that only one side has. So "remove docker
// images" is no example for "list docker images".
func Relevant(entries []Entry, query string, n int, strict func(Entry) bool) []Entry {
	q := words(query)
	if len(q) == 0 || n <= 0 {
		return nil
	}
	type scored struct {
		e        Entry
		shared   int
		unshared int
		idx      int
	}
	var cands []scored
	for i, e := range entries {
		ew := words(e.Request)
		shared := 0
		for w := range ew {
			if q[w] {
				shared++
			}
		}
		if shared == 0 {
			continue
		}
		unshared := len(ew) + len(q) - 2*shared
		// A short entry is easily contained in an unrelated query.
		near := shared > unshared || (shared == len(ew) && len(ew) > 2)
		if strict != nil && strict(e) && (!near || !sameAction(e.Request, query)) {
			continue
		}
		cands = append(cands, scored{e, shared, unshared, i})
	}
	sort.SliceStable(cands, func(a, b int) bool {
		x, y := cands[a], cands[b]
		if x.shared != y.shared {
			return x.shared > y.shared
		}
		if x.unshared != y.unshared {
			return x.unshared < y.unshared
		}
		return x.idx > y.idx
	})
	seen := map[string]bool{}
	var out []Entry
	for _, c := range cands {
		if seen[c.e.Command] {
			continue
		}
		seen[c.e.Command] = true
		out = append(out, c.e)
		if len(out) == n {
			break
		}
	}
	return out
}
