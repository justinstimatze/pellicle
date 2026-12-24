// Package render renders status.txt from status-input.json: a JSON document
// (file argument or stdin) holding Context lines, Contributions (a decision
// with the factors pushing and constraining it, and a durability marker)
// and Consequences (next and leads-to pairs). The three sections are told
// apart by shape, with no printed headers. It backs `pellicle status render`.
package render

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/justinstimatze/pellicle/internal/lint"
	"github.com/justinstimatze/pellicle/internal/statusdata"
	stdinpkg "github.com/justinstimatze/pellicle/internal/stdin"
)

const (
	// maxContextLines keeps the newest Context lines and drops the rest
	// silently: a glance-sized report holds only a few settled facts.
	maxContextLines = statusdata.MaxContext

	// maxContributions keeps the newest Contributions, at two lines each.
	maxContributions = statusdata.MaxContributions

	// maxConsequences keeps the newest Consequences: more than a couple of
	// live threads is more than a glance can hold.
	maxConsequences = statusdata.MaxConsequences

	// maxLineWords truncates any single free-text field to this many words,
	// as a safety valve for outliers. The number lives in internal/statusdata
	// so `pellicle status lint` checks the same budget.
	maxLineWords = statusdata.MaxFieldWords

	// tallyReserveChars is subtracted from maxLineChars when truncating a
	// Consequence's next text that will carry a tool-call tally suffix. It is
	// a character reservation because a word-count one misses fields made of
	// long identifiers.
	tallyReserveChars = 24

	// maxFactorsPerList is how many pushing or constraining items render per
	// Contribution. A real factor already runs close to one line's word
	// budget, so extra factors are dropped whole instead of cut mid-sentence.
	maxFactorsPerList = 1
)

// statusGlyph gives durability a shape -- hollow for provisional, filled
// for durable, the same open/settled encoding this report already uses
// for ☐/☑ on Consequences, rather than an arbitrary distinct icon.
func statusGlyph(durability string) string {
	if durability == "provisional" {
		return "○"
	}
	return "●"
}

// sanitizeText strips C0 control characters and DEL from free text before it
// reaches status.txt, so an embedded control byte cannot break the
// one-row-per-line layout or reach the Stop hook's systemMessage.
func sanitizeText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, s)
}

// sanitizeStatusData applies sanitizeText to every free-text field that
// render prints. RiskyCommand is left alone: render never displays it, and
// `pellicle hook bash-gate` reads it straight from status-input.json.
func sanitizeStatusData(d statusdata.StatusData) statusdata.StatusData {
	for i := range d.Context {
		d.Context[i] = sanitizeText(d.Context[i])
	}
	for i := range d.Contributions {
		d.Contributions[i].Decision = sanitizeText(d.Contributions[i].Decision)
		for j := range d.Contributions[i].Pushing {
			d.Contributions[i].Pushing[j] = sanitizeText(d.Contributions[i].Pushing[j])
		}
		for j := range d.Contributions[i].Constraining {
			d.Contributions[i].Constraining[j] = sanitizeText(d.Contributions[i].Constraining[j])
		}
	}
	for i := range d.Consequences {
		d.Consequences[i].Next = sanitizeText(d.Consequences[i].Next)
		d.Consequences[i].LeadsTo = sanitizeText(d.Consequences[i].LeadsTo)
	}
	return d
}

// capStatusData keeps only the newest entries render would show.
func capStatusData(d statusdata.StatusData) statusdata.StatusData {
	if len(d.Context) > maxContextLines {
		d.Context = d.Context[len(d.Context)-maxContextLines:]
	}
	if len(d.Contributions) > maxContributions {
		d.Contributions = d.Contributions[len(d.Contributions)-maxContributions:]
	}
	if len(d.Consequences) > maxConsequences {
		d.Consequences = d.Consequences[len(d.Consequences)-maxConsequences:]
	}
	return d
}

// pruneInput cuts the context, contributions and consequences arrays of the
// status-input.json document in raw down to the entries render shows, and
// reports whether it cut anything. It edits the raw JSON values: every
// top-level key and every field of every kept entry survives as written,
// key order is kept, and an empty array stays "[]". When nothing exceeds a
// cap it returns raw unchanged.
func pruneInput(raw []byte) ([]byte, bool, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, false, fmt.Errorf("not a JSON object")
	}
	var keys []string
	vals := map[string]json.RawMessage{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, false, err
		}
		key, _ := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, false, err
		}
		if _, dup := vals[key]; !dup {
			keys = append(keys, key)
		}
		vals[key] = v
	}
	caps := map[string]int{"context": maxContextLines, "contributions": maxContributions, "consequences": maxConsequences}
	changed := false
	for key, limit := range caps {
		var items []json.RawMessage
		if json.Unmarshal(vals[key], &items) != nil || len(items) <= limit {
			continue
		}
		b, err := marshalNoEscape(items[len(items)-limit:])
		if err != nil {
			return nil, false, err
		}
		vals[key] = b
		changed = true
	}
	if !changed {
		return raw, false, nil
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, k := range keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		kb, _ := marshalNoEscape(k)
		buf.Write(kb)
		buf.WriteByte(':')
		buf.Write(vals[k])
	}
	buf.WriteByte('}')
	var out bytes.Buffer
	if err := json.Indent(&out, buf.Bytes(), "", "  "); err != nil {
		return nil, false, err
	}
	out.WriteByte('\n')
	return out.Bytes(), true, nil
}

// marshalNoEscape marshals v without HTML escaping so "<", ">" and "&" stay
// readable in the file.
func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// toolCount is the sidecar `pellicle hook tool-count` increments on every
// tool call and `pellicle status render` resets whenever the goal changes.
// It gives the report an externally computed effort figure next to the
// current goal, since Claude cannot reliably notice its own rabbit hole.
type toolCount struct {
	Goal  string `json:"goal"`
	Count int    `json:"count"`
	Since int64  `json:"since"`
}

// expireAfterCalls is the tool-call count past which the newest Consequence
// is dropped from the report. 25 is a first guess, not a measured value.
const expireAfterCalls = 25

// expireStaleConsequence hides the newest Consequence from the view once tc's
// tally crosses expireAfterCalls, so a goal that has sat that long stops
// showing as current. The input file keeps it. The tally only counts when tc.Goal matches that Consequence's
// next text; loadToolTally guarantees that by resetting on a changed goal.
func expireStaleConsequence(d statusdata.StatusData, tc toolCount) statusdata.StatusData {
	if len(d.Consequences) == 0 {
		return d
	}
	goal := d.Consequences[len(d.Consequences)-1].Next
	if tc.Goal != goal || tc.Count <= expireAfterCalls {
		return d
	}
	d.Consequences = d.Consequences[:len(d.Consequences)-1]
	return d
}

// toolCountFile is looked up in -dir, else the working directory, never
// beside -out: it is the file `pellicle hook tool-count` reads and writes,
// and the Stop hook passes that hook's project directory as -dir.
const toolCountFile = ".pellicle-tool-count.json"

// readToolCount reads the sidecar at path. A missing or malformed file gives
// the zero value, which syncToolCount treats as "no goal recorded" and
// overwrites on the next render.
func readToolCount(path string) toolCount {
	raw, err := os.ReadFile(path)
	if err != nil {
		return toolCount{}
	}
	var tc toolCount
	if err := json.Unmarshal(raw, &tc); err != nil {
		return toolCount{}
	}
	return tc
}

// writeToolCount persists a reset tally. A concurrent increment from
// `pellicle hook tool-count` may be lost; the tally only needs to be roughly
// right.
func writeToolCount(path string, tc toolCount) error {
	raw, err := json.Marshal(tc)
	if err != nil {
		return err
	}
	return atomicWriteFile(path, raw, 0o644)
}

// atomicWriteFile writes data to path through a temp file in the same
// directory and a rename, so a reader never sees a partial write. A symlink
// at path is followed, so the real file is replaced and the link stays. An
// existing file keeps its mode; perm applies only to a new file.
func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	if fi, err := os.Stat(path); err == nil {
		perm = fi.Mode().Perm()
	}
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, filepath.Base(path)+".tmp*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	_, writeErr := tmp.Write(data)
	closeErr := tmp.Close()
	if writeErr != nil {
		_ = os.Remove(tmpPath) // best effort: the write already failed
		return writeErr
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath) // best effort: the write already failed
		return closeErr
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		_ = os.Remove(tmpPath) // best effort: the write already failed
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath) // best effort: the write already failed
		return err
	}
	return nil
}

// syncToolCount reports whether goal is the one cur already tracks. A
// different goal, or a zero cur, resets the tally to zero so one goal's
// effort is never charged to another. A matching goal returns cur unchanged;
// incrementing is `pellicle hook tool-count`'s job.
func syncToolCount(cur toolCount, goal string, now int64) (toolCount, bool) {
	if cur.Goal == goal {
		return cur, false
	}
	return toolCount{Goal: goal, Count: 0, Since: now}, true
}

// loadToolTally reads the sidecar at path, writes a reset back when the goal
// changed, and returns the tally to display. A write failure is returned but
// never fails the render.
func loadToolTally(path, goal string, now int64) (toolCount, error) {
	cur := readToolCount(path)
	tc, changed := syncToolCount(cur, goal, now)
	if !changed {
		return tc, nil
	}
	return tc, writeToolCount(path, tc)
}

// formatDuration renders elapsed seconds as seconds below a minute and whole
// minutes above, so a just-reset goal reads "3s" rather than "0m".
func formatDuration(seconds int64) string {
	if seconds < 0 {
		seconds = 0
	}
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	return fmt.Sprintf("%dm", seconds/60)
}

// formatToolTally renders the call count and elapsed time appended to the
// current goal's next line. It states the facts and passes no verdict.
func formatToolTally(count int, elapsedSeconds int64) string {
	call := "calls"
	if count == 1 {
		call = "call"
	}
	return fmt.Sprintf("  — %d %s, %s", count, call, formatDuration(elapsedSeconds))
}

// maxLineChars is a hard character cap under the word cap. strings.Fields
// counts a URL or a run of CJK text as one word, so the word cap alone never
// fires on it.
const maxLineChars = 140

// truncateWords cuts s to at most n words, appending "…" if anything was
// dropped, then applies the maxLineChars cap.
func truncateWords(s string, n int) string {
	return truncateWordsCharCap(s, n, maxLineChars)
}

// truncateWordsCharCap is truncateWords with an explicit character cap, for a
// Consequence's next text that must leave room for a tally suffix.
func truncateWordsCharCap(s string, n, charCap int) string {
	words := strings.Fields(s)
	if len(words) > n {
		s = strings.Join(words[:n], " ") + "…"
	}
	if utf8.RuneCountInString(s) > charCap {
		runes := []rune(s)
		if charCap < 1 {
			charCap = 1
		}
		s = string(runes[:charCap-1]) + "…"
	}
	// Escaping runs after truncation so the caps count content, not
	// backslashes, and a cut cannot split an escape from its character.
	return escapeMarkdown(s)
}

// markdownEscaper escapes backticks, asterisks and underscores, which could
// otherwise open a code span or emphasis run that swallows the rest of the
// report. It applies at render time only, so status-input.json keeps the
// original text.
var markdownEscaper = strings.NewReplacer("`", "\\`", "*", "\\*", "_", "\\_")

func escapeMarkdown(s string) string {
	return markdownEscaper.Replace(s)
}

// joinTruncated renders the first maxItems of items as one line joined with
// "; ". Each item is truncated to perItemWords on its own before joining, so
// a long first item cannot swallow a later one.
func joinTruncated(items []string, maxItems, perItemWords int) string {
	if len(items) > maxItems {
		items = items[:maxItems]
	}
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = truncateWords(it, perItemWords)
	}
	return strings.Join(parts, "; ")
}

// cappedContributions returns d's Contributions capped to maxContributions,
// shared by render and validateStatusData so validation covers exactly the
// entries shown.
func cappedContributions(d statusdata.StatusData) []statusdata.Contribution {
	c := d.Contributions
	if len(c) > maxContributions {
		c = c[len(c)-maxContributions:]
	}
	return c
}

// render renders d as markdown, the format of status.txt: a header line
// (when the content was written, and the over-budget count), then Context,
// Contributions and Consequences. toolTally is pre-formatted and, when non-empty, appended to
// the last Consequence shown. render never reads the tool-count file itself;
// Main decides whether there is a tally.
func render(d statusdata.StatusData, toolTally string, written time.Time) (string, error) {
	var b strings.Builder

	context := d.Context
	if len(context) > maxContextLines {
		context = context[len(context)-maxContextLines:]
	}
	for _, line := range context {
		fmt.Fprintf(&b, "- ☑ %s\n", truncateWords(line, maxLineWords))
	}

	contributions := cappedContributions(d)
	if len(contributions) > 0 {
		b.WriteString("\n**Contributions**\n")
		for _, c := range contributions {
			fmt.Fprintf(&b, "- %s %s\n", statusGlyph(c.Durability), truncateWords(c.Decision, maxLineWords))
			fmt.Fprintf(&b, "  - ↑ %s\n", joinTruncated(c.Pushing, maxFactorsPerList, maxLineWords))
			fmt.Fprintf(&b, "  - ↓ %s\n", joinTruncated(c.Constraining, maxFactorsPerList, maxLineWords))
		}
	}

	if len(d.Consequences) > 0 {
		consequences := d.Consequences
		if len(consequences) > maxConsequences {
			consequences = consequences[len(consequences)-maxConsequences:]
		}
		b.WriteString("\n**Consequences**\n")
		for i, c := range consequences {
			tally := ""
			if i == len(consequences)-1 {
				tally = toolTally
			}
			nextCharCap := maxLineChars
			if tally != "" {
				nextCharCap = maxLineChars - tallyReserveChars
			}
			if c.Risky {
				fmt.Fprintf(&b, "- ⚠ %s%s\n", truncateWordsCharCap(c.Next, maxLineWords, nextCharCap), tally)
			} else {
				fmt.Fprintf(&b, "- ☐ %s%s\n", truncateWordsCharCap(c.Next, maxLineWords, nextCharCap), tally)
			}
			fmt.Fprintf(&b, "  ↳ %s\n", truncateWords(c.LeadsTo, maxLineWords))
		}
	}

	var over int
	for _, f := range statusdata.ExtractFields(d) {
		if _, isOver := statusdata.OverBudget(f); isOver {
			over++
		}
	}
	diag := ""
	if over > 0 {
		word := "fields"
		if over == 1 {
			word = "field"
		}
		diag = fmt.Sprintf(" — %d %s over budget", over, word)
	}

	header := fmt.Sprintf("### pellicle — updated %s%s\n\n", formatWritten(written, time.Now()), diag)
	return header + b.String(), nil
}

// formatWritten renders when the content was written: the time of day, with
// the date in front when that was not today.
func formatWritten(written, now time.Time) string {
	written = written.In(now.Location())
	if written.Format(time.DateOnly) != now.Format(time.DateOnly) {
		return written.Format("2006-01-02 15:04:05")
	}
	return written.Format("15:04:05")
}

// initTemplate is the placeholder scaffold written by -init. `risky` and
// `risky_command` are optional and left out of it.
const initTemplate = `{
  "context": [
    "REPLACE ME: one settled fact, newest last"
  ],
  "contributions": [
    {
      "decision": "REPLACE ME: a decision that actually happened",
      "pushing": ["REPLACE ME: a checkable factor driving it (cite a standing value as \"<value name>: took X over Y\")"],
      "constraining": ["REPLACE ME: a checkable factor bounding or limiting it"],
      "durability": "provisional"
    }
  ],
  "consequences": [
    {
      "next": "REPLACE ME: the actual next action",
      "leads_to": "REPLACE ME: where that action leads",
      "risky": false
    }
  ]
}
`

// Main runs `pellicle status render` and returns the exit code.
func Main(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status render", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "output path (default: stdout)")
	dir := fs.String("dir", "", "directory holding "+toolCountFile+" (default: the working directory)")
	initFlag := fs.Bool("init", false, "write a starter status-input.json to the current directory and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fail := func(format string, a ...any) int {
		_, _ = fmt.Fprintf(stderr, "pellicle status render: "+format+"\n", a...)
		return 1
	}

	if *initFlag {
		const path = "status-input.json"
		if _, err := os.Stat(path); err == nil {
			return fail("%s already exists, not overwriting", path)
		}
		if err := os.WriteFile(path, []byte(initTemplate), 0o644); err != nil {
			return fail("write %s: %v", path, err)
		}
		_, _ = fmt.Fprintf(stdout, "wrote %s -- replace every REPLACE ME line with real content (pellicle status render refuses until you do), then run: pellicle status render\n", path)
		return 0
	}

	var raw []byte
	var err error
	var inputPath string
	outPath := *out
	// A file argument, else status-input.json in the working directory, else
	// stdin; "-" forces stdin. Stdin is read with a deadline and never from a
	// terminal.
	const defaultInput = "status-input.json"
	rest := fs.Args()
	switch {
	case len(rest) > 0 && rest[0] != "-":
		inputPath = rest[0]
		raw, err = os.ReadFile(inputPath)
	case len(rest) == 0 && fileExists(defaultInput):
		inputPath = defaultInput
		if outPath == "" {
			outPath = "status.txt"
		}
		raw, err = os.ReadFile(inputPath)
	case stdin == nil || isTerminal(stdin):
		return fail("no %s here and nothing piped in; run `pellicle status render -init` to create one", defaultInput)
	default:
		raw, err = stdinpkg.ReadAll(stdin, stdinpkg.User)
		if err != nil {
			return fail("read stdin: %v", err)
		}
	}
	if err != nil {
		return fail("read input: %v", err)
	}
	// The header dates the content, not this render: the Stop hook renders
	// every turn, including turns that left the file alone. Stdin has no
	// date, so it counts as written now.
	written := time.Now()
	if inputPath != "" {
		if fi, err := os.Stat(inputPath); err == nil {
			written = fi.ModTime()
		}
	}

	var d statusdata.StatusData
	if err := json.Unmarshal(raw, &d); err != nil {
		return fail("parse JSON: %v", err)
	}
	// Validate the whole file, before the caps, so a reason names the entry
	// as it sits in the file. Only entries render shows can be errors.
	if errs, _ := lint.Validate(d, ""); len(errs) > 0 {
		return fail("%s", errs[0].Line)
	}
	d = sanitizeStatusData(d)
	d = capStatusData(d)

	// The tally needs a current goal, so it is computed only when there is a
	// Consequence. The count file is read from -dir, else the working
	// directory (see toolCountFile).
	var toolTally string
	var tc toolCount
	if len(d.Consequences) > 0 {
		now := time.Now().Unix()
		goal := d.Consequences[len(d.Consequences)-1].Next
		var err error
		countPath := filepath.Join(*dir, toolCountFile)
		tc, err = loadToolTally(countPath, goal, now)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "pellicle status render: write %s: %v\n", countPath, err)
		}
		d = expireStaleConsequence(d, tc)
		if len(d.Consequences) > 0 {
			toolTally = formatToolTally(tc.Count, now-tc.Since)
		}
	}

	rendered, err := render(d, toolTally, written)
	if err != nil {
		return fail("%v", err)
	}

	if outPath == "" {
		_, _ = fmt.Fprint(stdout, rendered)
		return 0
	}
	if err := atomicWriteFile(outPath, []byte(rendered), 0o644); err != nil {
		return fail("write %s: %v", outPath, err)
	}
	if *out == "" {
		_, _ = fmt.Fprintf(stdout, "wrote %s\n", outPath)
	}

	// Cut the input file down to the entries the report shows, but only when
	// a cap actually removed some, and only for a real file path: stdin has
	// nothing to write back to. Fields render does not know are kept, and an
	// entry hidden only by expiry stays in the file.
	if inputPath != "" {
		pruned, changed, err := pruneInput(raw)
		if err != nil {
			return fail("prune %s: %v", inputPath, err)
		}
		if changed {
			if err := atomicWriteFile(inputPath, pruned, 0o644); err != nil {
				return fail("write pruned %s: %v", inputPath, err)
			}
		}
	}
	return 0
}

// isTerminal reports whether r is a terminal (or other character device)
// rather than a pipe or file.
func fileExists(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir()
}

func isTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}
