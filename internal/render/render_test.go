package render

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/justinstimatze/pellicle/internal/statusdata"
	stdinpkg "github.com/justinstimatze/pellicle/internal/stdin"
)

func TestTruncateWords(t *testing.T) {
	short := "three word phrase"
	if got := truncateWords(short, 10); got != short {
		t.Errorf("truncateWords(%q, 10) = %q, want unchanged", short, got)
	}

	long := "one two three four five six seven eight nine ten eleven twelve"
	got := truncateWords(long, 10)
	want := "one two three four five six seven eight nine ten…"
	if got != want {
		t.Errorf("truncateWords(long, 10) = %q, want %q", got, want)
	}
}

func TestRenderTruncatesLongContextLine(t *testing.T) {
	var words []string
	for i := 1; i <= maxLineWords+5; i++ {
		words = append(words, fmt.Sprintf("word%d", i))
	}
	long := strings.Join(words, " ")
	out, err := render(statusdata.StatusData{Context: []string{long}}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	over := fmt.Sprintf("word%d", maxLineWords+1)
	if strings.Contains(out, over) {
		t.Errorf("%s present -- render should have truncated at maxLineWords (%d)", over, maxLineWords)
	}
	if !strings.Contains(out, "…") {
		t.Error("no truncation marker -- a cut line should end in an ellipsis")
	}
}

func TestRenderDiagnosticSilentWhenNothingOverBudget(t *testing.T) {
	out, err := render(statusdata.StatusData{Context: []string{"a short settled fact"}}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "over budget") {
		t.Errorf("clean input should not mention \"over budget\": %s", out)
	}
}

func TestRenderDiagnosticCountsFieldsAboutToBeTruncated(t *testing.T) {
	var words []string
	for i := 1; i <= maxLineWords+5; i++ {
		words = append(words, fmt.Sprintf("word%d", i))
	}
	long := strings.Join(words, " ")
	d := statusdata.StatusData{Context: []string{long}, Consequences: []statusdata.Consequence{{Next: long, LeadsTo: "x"}}}
	out, err := render(d, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "2 fields over budget") {
		t.Errorf("expected \"2 fields over budget\" in divider, got: %s", out)
	}
}

func TestRenderContextCap(t *testing.T) {
	var lines []string
	for i := 0; i < 15; i++ {
		lines = append(lines, "line "+string(rune('a'+i)))
	}
	out, err := render(statusdata.StatusData{Context: lines}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "☑"); n != maxContextLines {
		t.Errorf("got %d context lines rendered, want %d (cap)", n, maxContextLines)
	}
	if !strings.Contains(out, "line "+string(rune('a'+14))) {
		t.Error("newest line missing -- cap should keep the newest, not the oldest")
	}
	if strings.Contains(out, "line a\n") {
		t.Error("oldest line present -- cap should have dropped it")
	}
}

func TestRenderContributionsCap(t *testing.T) {
	var cs []statusdata.Contribution
	for i := 0; i < maxContributions+3; i++ {
		cs = append(cs, statusdata.Contribution{
			Decision: "decision " + string(rune('a'+i)),
			Pushing:  []string{"p"}, Constraining: []string{"c"}, Durability: "durable",
		})
	}
	out, err := render(statusdata.StatusData{Contributions: cs}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "●"); n != maxContributions {
		t.Errorf("got %d contributions rendered, want %d (cap)", n, maxContributions)
	}
	last := "decision " + string(rune('a'+maxContributions+2))
	if !strings.Contains(out, last) {
		t.Error("newest contribution missing -- cap should keep the newest, not the oldest")
	}
	if strings.Contains(out, "decision a\n") {
		t.Error("oldest contribution present -- cap should have dropped it")
	}
}

func TestRenderShowsPushingAndConstraining(t *testing.T) {
	cs := []statusdata.Contribution{
		{Decision: "d1", Pushing: []string{"ships faster"}, Constraining: []string{"only two hours before the demo"}, Durability: "durable"},
	}
	out, err := render(statusdata.StatusData{Contributions: cs}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "  - ↑ ") || !strings.Contains(out, "ships faster") {
		t.Error("pushing line missing from output")
	}
	if !strings.Contains(out, "  - ↓ ") || !strings.Contains(out, "only two hours before the demo") {
		t.Error("constraining line missing from output")
	}
}

func TestRenderKeepsOnlyFirstFactorPerDirection(t *testing.T) {
	// A second factor is dropped whole, not half-rendered (see joinTruncated).
	cs := []statusdata.Contribution{
		{Decision: "d1", Pushing: []string{"factor A", "factor B"}, Constraining: []string{"limit X", "limit Y"}, Durability: "durable"},
	}
	out, err := render(statusdata.StatusData{Contributions: cs}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "factor A") {
		t.Error("first pushing factor missing")
	}
	if strings.Contains(out, "factor B") {
		t.Error("second pushing factor rendered -- maxFactorsPerList should keep only the first")
	}
	if !strings.Contains(out, "limit X") {
		t.Error("first constraining factor missing")
	}
	if strings.Contains(out, "limit Y") {
		t.Error("second constraining factor rendered -- maxFactorsPerList should keep only the first")
	}
}

func TestRenderCapsFactorsPerList(t *testing.T) {
	var pushing []string
	for i := 0; i < maxFactorsPerList+3; i++ {
		pushing = append(pushing, fmt.Sprintf("factor%d", i))
	}
	cs := []statusdata.Contribution{{Decision: "d", Pushing: pushing, Constraining: []string{"c"}, Durability: "durable"}}
	out, err := render(statusdata.StatusData{Contributions: cs}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	over := fmt.Sprintf("factor%d", maxFactorsPerList)
	if strings.Contains(out, over) {
		t.Errorf("%s present -- pushing should have kept only the first %d factors", over, maxFactorsPerList)
	}
	if !strings.Contains(out, "factor0") {
		t.Error("first factor missing -- cap should keep the first factors, not drop them all")
	}
}

func TestRenderRiskyConsequenceUsesWarningGlyph(t *testing.T) {
	cs := []statusdata.Consequence{
		{Next: "routine cleanup", LeadsTo: "l"},
		{Next: "force-push to main", LeadsTo: "l", Risky: true},
	}
	out, err := render(statusdata.StatusData{Consequences: cs}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "⚠ force-push to main") {
		t.Error("risky Consequence should render with the ⚠ glyph")
	}
	if !strings.Contains(out, "☐ routine cleanup") {
		t.Error("non-risky Consequence should still render with the plain ☐ glyph")
	}
}

func TestRenderAcceptsRiskyCommandWithoutDisplayingIt(t *testing.T) {
	// risky_command is operational metadata for pellicle hook bash-gate, not
	// reader-facing content -- render() should accept the field (not choke
	// on it) but never print the literal command text into status.txt.
	cs := []statusdata.Consequence{
		{Next: "force-push to main", LeadsTo: "l", Risky: true, RiskyCommand: "push --force"},
	}
	out, err := render(statusdata.StatusData{Consequences: cs}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "⚠ force-push to main") {
		t.Error("risky Consequence with risky_command set should still render with the ⚠ glyph")
	}
	if strings.Contains(out, "push --force") {
		t.Error("risky_command text should not appear in rendered output -- it's operational metadata, not reader-facing content")
	}
}

func TestRenderConsequencesCap(t *testing.T) {
	var cs []statusdata.Consequence
	for i := 0; i < maxConsequences+3; i++ {
		cs = append(cs, statusdata.Consequence{Next: "next " + string(rune('a'+i)), LeadsTo: "leads to"})
	}
	out, err := render(statusdata.StatusData{Consequences: cs}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out, "- ☐ "); n != maxConsequences {
		t.Errorf("got %d consequences rendered, want %d (cap)", n, maxConsequences)
	}
	last := "next " + string(rune('a'+maxConsequences+2))
	if !strings.Contains(out, last) {
		t.Error("newest consequence missing -- cap should keep the newest, not the oldest")
	}
	if strings.Contains(out, "next a\n") {
		t.Error("oldest consequence present -- cap should have dropped it")
	}
}

func TestRenderRefusesInvalidContributions(t *testing.T) {
	cases := []struct{ name, contribution, want string }{
		{"empty pushing", `{"decision":"d","pushing":[],"constraining":["c"],"durability":"durable"}`, "contributions[0].pushing is empty"},
		{"empty constraining", `{"decision":"d","pushing":["p"],"constraining":[],"durability":"durable"}`, "contributions[0].constraining is empty"},
		{"bad durability", `{"decision":"d","pushing":["p"],"constraining":["c"],"durability":"sort-of"}`, "contributions[0].durability must be"},
		{"starter text", `{"decision":"REPLACE ME: x","pushing":["p"],"constraining":["c"],"durability":"durable"}`, "contributions[0].decision still holds the starter text"},
	}
	for _, c := range cases {
		var out, errb strings.Builder
		in := `{"contributions":[` + c.contribution + `]}`
		if code := Main(nil, strings.NewReader(in), &out, &errb); code != 1 || !strings.Contains(errb.String(), c.want) || out.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want %q", c.name, code, out.String(), errb.String(), c.want)
		}
	}
}

func TestSyncToolCountNewGoalResets(t *testing.T) {
	cur := toolCount{Goal: "old goal", Count: 14, Since: 1000}
	tc, changed := syncToolCount(cur, "new goal", 2000)
	if !changed {
		t.Fatal("differing goal: want changed=true")
	}
	if tc != (toolCount{Goal: "new goal", Count: 0, Since: 2000}) {
		t.Errorf("syncToolCount = %+v, want {new goal, 0, 2000}", tc)
	}
}

func TestSyncToolCountSameGoalPreserved(t *testing.T) {
	cur := toolCount{Goal: "same goal", Count: 14, Since: 1000}
	tc, changed := syncToolCount(cur, "same goal", 9999)
	if changed {
		t.Fatal("matching goal: want changed=false")
	}
	if tc != cur {
		t.Errorf("syncToolCount = %+v, want cur returned unchanged (%+v)", tc, cur)
	}
}

func TestSyncToolCountMissingPriorGoalTreatedAsNew(t *testing.T) {
	// The zero value (what readToolCount returns for a missing or
	// malformed sidecar) has Goal == "" -- that must not accidentally
	// match a real goal and skip the reset.
	tc, changed := syncToolCount(toolCount{}, "first real goal", 500)
	if !changed {
		t.Fatal("zero-value cur: want changed=true (no prior goal to match)")
	}
	if tc != (toolCount{Goal: "first real goal", Count: 0, Since: 500}) {
		t.Errorf("syncToolCount = %+v, want {first real goal, 0, 500}", tc)
	}
}

func TestExpireStaleConsequenceDropsPastThreshold(t *testing.T) {
	d := statusdata.StatusData{
		Consequences: []statusdata.Consequence{
			{Next: "an old, still-pending goal", LeadsTo: "x"},
		},
	}
	tc := toolCount{Goal: "an old, still-pending goal", Count: expireAfterCalls + 1, Since: 0}
	got := expireStaleConsequence(d, tc)
	if len(got.Consequences) != 0 {
		t.Errorf("got %d Consequences, want 0 -- a goal past expireAfterCalls should be dropped", len(got.Consequences))
	}
}

func TestExpireStaleConsequenceKeepsFreshGoal(t *testing.T) {
	d := statusdata.StatusData{
		Consequences: []statusdata.Consequence{
			{Next: "a fresh goal", LeadsTo: "x"},
		},
	}
	tc := toolCount{Goal: "a fresh goal", Count: expireAfterCalls, Since: 0}
	got := expireStaleConsequence(d, tc)
	if len(got.Consequences) != 1 {
		t.Errorf("got %d Consequences, want 1 -- exactly at the threshold should not expire yet", len(got.Consequences))
	}
}

func TestExpireStaleConsequenceIgnoresTallyForADifferentGoal(t *testing.T) {
	// tc tracking a stale, already-superseded goal must never be applied
	// to the CURRENT newest Consequence just because it's also over the
	// threshold -- that would expire fresh content off a count that was
	// never actually counting it.
	d := statusdata.StatusData{
		Consequences: []statusdata.Consequence{
			{Next: "a brand new goal", LeadsTo: "x"},
		},
	}
	tc := toolCount{Goal: "a different, older goal", Count: expireAfterCalls + 50, Since: 0}
	got := expireStaleConsequence(d, tc)
	if len(got.Consequences) != 1 {
		t.Error("a tally for a different goal should never expire the current one")
	}
}

func TestExpireStaleConsequenceNoopOnEmpty(t *testing.T) {
	got := expireStaleConsequence(statusdata.StatusData{}, toolCount{Count: 999})
	if len(got.Consequences) != 0 {
		t.Error("no Consequences to begin with should stay that way")
	}
}

func TestReadToolCountMissingFile(t *testing.T) {
	dir := t.TempDir()
	tc := readToolCount(filepath.Join(dir, "does-not-exist.json"))
	if tc != (toolCount{}) {
		t.Errorf("readToolCount on missing file = %+v, want the zero value", tc)
	}
}

func TestReadToolCountMalformedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".pellicle-tool-count.json")
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	tc := readToolCount(path)
	if tc != (toolCount{}) {
		t.Errorf("readToolCount on malformed file = %+v, want the zero value (same as missing)", tc)
	}
}

func TestWriteReadToolCountRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".pellicle-tool-count.json")
	want := toolCount{Goal: "ship it", Count: 7, Since: 42}
	if err := writeToolCount(path, want); err != nil {
		t.Fatal(err)
	}
	if got := readToolCount(path); got != want {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}
}

func TestLoadToolTallyNewGoalResetsAndPersists(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".pellicle-tool-count.json")
	if err := writeToolCount(path, toolCount{Goal: "old goal", Count: 9, Since: 100}); err != nil {
		t.Fatal(err)
	}
	tc, err := loadToolTally(path, "new goal", 500)
	if err != nil {
		t.Fatal(err)
	}
	if tc != (toolCount{Goal: "new goal", Count: 0, Since: 500}) {
		t.Errorf("loadToolTally = %+v, want reset to {new goal, 0, 500}", tc)
	}
	// The reset has to actually land on disk, not just be returned --
	// the NEXT render (and every tool call in between, via
	// pellicle hook tool-count) needs to see it too.
	if onDisk := readToolCount(path); onDisk != tc {
		t.Errorf("on-disk state after reset = %+v, want it to match the returned tally %+v", onDisk, tc)
	}
}

func TestLoadToolTallySameGoalPreservesCountAndDoesNotWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".pellicle-tool-count.json")
	if err := writeToolCount(path, toolCount{Goal: "steady goal", Count: 14, Since: 100}); err != nil {
		t.Fatal(err)
	}
	// Make the file itself read-only so any write attempt (not just a
	// changed one) would fail -- proves the same-goal branch genuinely
	// skips the write rather than happening to round-trip identical
	// bytes. Incrementing count is pellicle hook tool-count's job on the
	// next tool call, not this function's.
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o600) })

	tc, err := loadToolTally(path, "steady goal", 9999)
	if err != nil {
		t.Fatalf("loadToolTally on a matching goal attempted a write: %v", err)
	}
	if tc.Count != 14 || tc.Since != 100 {
		t.Errorf("loadToolTally = %+v, want the existing count/since preserved (14, 100)", tc)
	}
}

func TestLoadToolTallyThenRenderEndToEnd(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".pellicle-tool-count.json")
	if err := writeToolCount(path, toolCount{Goal: "ship the tally", Count: 14, Since: 1000}); err != nil {
		t.Fatal(err)
	}
	now := int64(1000 + 23*60 + 7) // same goal, 23m7s later
	tc, err := loadToolTally(path, "ship the tally", now)
	if err != nil {
		t.Fatal(err)
	}
	tally := formatToolTally(tc.Count, now-tc.Since)
	out, err := render(statusdata.StatusData{Consequences: []statusdata.Consequence{{Next: "ship the tally", LeadsTo: "l"}}}, tally, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "14 calls, 23m") {
		t.Errorf("end-to-end tally missing from render output; got:\n%s", out)
	}
}

func TestFormatDurationSubMinuteReadsAsSeconds(t *testing.T) {
	cases := []struct {
		seconds int64
		want    string
	}{
		{0, "0s"},
		{1, "1s"},
		{59, "59s"},
	}
	for _, c := range cases {
		if got := formatDuration(c.seconds); got != c.want {
			t.Errorf("formatDuration(%d) = %q, want %q", c.seconds, got, c.want)
		}
	}
}

func TestFormatDurationMinutesAndAbove(t *testing.T) {
	cases := []struct {
		seconds int64
		want    string
	}{
		{60, "1m"},
		{119, "1m"}, // whole minutes only, no fractional/rounded-up minute
		{1380, "23m"},
	}
	for _, c := range cases {
		if got := formatDuration(c.seconds); got != c.want {
			t.Errorf("formatDuration(%d) = %q, want %q", c.seconds, got, c.want)
		}
	}
}

func TestFormatToolTallySingularVsPluralCalls(t *testing.T) {
	one := formatToolTally(1, 5)
	if !strings.Contains(one, "1 call,") || strings.Contains(one, "1 calls,") {
		t.Errorf("formatToolTally(1, ...) = %q, want singular \"1 call,\"", one)
	}
	many := formatToolTally(14, 5)
	if !strings.Contains(many, "14 calls,") {
		t.Errorf("formatToolTally(14, ...) = %q, want \"14 calls,\"", many)
	}
}

func TestFormatToolTallyFreshlyResetGoalReadsZeroCalls(t *testing.T) {
	got := formatToolTally(0, 0)
	if !strings.Contains(got, "0 calls, 0s") {
		t.Errorf("formatToolTally(0, 0) = %q, want it to contain \"0 calls, 0s\" for a just-reset goal", got)
	}
}

func TestRenderAppendsToolTallyToLastConsequenceOnly(t *testing.T) {
	cs := []statusdata.Consequence{
		{Next: "first next", LeadsTo: "l1"},
		{Next: "second next", LeadsTo: "l2"},
	}
	out, err := render(statusdata.StatusData{Consequences: cs}, "  — 14 calls, 23m", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "☐ second next  — 14 calls, 23m") {
		t.Errorf("tally missing or misplaced on the newest Consequence; got:\n%s", out)
	}
	if strings.Contains(out, "first next  — 14 calls, 23m") {
		t.Error("tally should not repeat on an older Consequence still shown under the cap")
	}
}

func TestRenderReservesRoomForToolTallyWhenTruncatingNext(t *testing.T) {
	// A field can sit under the word cap and still run long in characters
	// (long identifiers), so appending the tally must not push the line past
	// the character cap.
	next := "commit wiring drivers/constraints into -headline (headlineLines reorder, tests, README, CHANGELOG), then make install and git push"

	withoutTally, err := render(statusdata.StatusData{Consequences: []statusdata.Consequence{{Next: next, LeadsTo: "l"}}}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	withTally, err := render(statusdata.StatusData{Consequences: []statusdata.Consequence{{Next: next, LeadsTo: "l"}}}, "  — 50 calls, 566m", time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(withoutTally, "git push") {
		t.Errorf("without a tally, expected next rendered in full (it's under both caps); got:\n%s", withoutTally)
	}
	for _, line := range strings.Split(withTally, "\n") {
		if !strings.HasPrefix(line, "- ☐ ") {
			continue
		}
		if l := utf8.RuneCountInString(line); l > maxLineChars+len("- ☐ ")+30 {
			t.Errorf("next+tally line ran to %d visible chars, want it bounded near maxLineChars; got:\n%s", l, line)
		}
	}
	if strings.Contains(withTally, "git push  — 50 calls, 566m") {
		t.Error("with a tally present, next should be truncated shorter than the full text -- the tally shouldn't just tack onto an unshortened line")
	}
}

func TestRenderOmitsToolTallyWhenEmpty(t *testing.T) {
	cs := []statusdata.Consequence{{Next: "only next", LeadsTo: "l"}}
	out, err := render(statusdata.StatusData{Consequences: cs}, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// "—" alone isn't a safe check anymore -- the header line ("### pellicle
	// — updated ...") always carries one. The tally's own signature is the
	// call count.
	if strings.Contains(out, "calls,") || strings.Contains(out, "call,") {
		t.Error("empty toolTally should add nothing to the rendered output")
	}
}

func TestSanitizeTextStripsEscapeSequences(t *testing.T) {
	in := "before\x1b[31mred\x1b]52;c;ZXZpbA==\x07after"
	got := sanitizeText(in)
	if strings.ContainsAny(got, "\x1b\x07") {
		t.Errorf("control bytes survived sanitizeText: %q", got)
	}
	want := "before[31mred]52;c;ZXZpbA==after"
	if got != want {
		t.Errorf("sanitizeText(%q) = %q, want %q", in, got, want)
	}
}

func TestSanitizeTextPreservesOrdinaryUnicodeText(t *testing.T) {
	in := "a plain line with émoji 🎯 and 日本語"
	if got := sanitizeText(in); got != in {
		t.Errorf("sanitizeText should not touch non-control text: got %q, want %q", got, in)
	}
}

func TestSanitizeStatusDataCoversEveryRenderedField(t *testing.T) {
	esc := "poison\x1b[2Jtext"
	d := statusdata.StatusData{
		Context: []string{esc},
		Contributions: []statusdata.Contribution{{
			Decision: esc, Pushing: []string{esc}, Constraining: []string{esc}, Durability: "durable",
		}},
		Consequences: []statusdata.Consequence{{Next: esc, LeadsTo: esc}},
	}
	got := sanitizeStatusData(d)
	fields := []string{
		got.Context[0],
		got.Contributions[0].Decision, got.Contributions[0].Pushing[0], got.Contributions[0].Constraining[0],
		got.Consequences[0].Next, got.Consequences[0].LeadsTo,
	}
	for i, f := range fields {
		if strings.ContainsRune(f, 0x1b) {
			t.Errorf("field %d still contains ESC after sanitizeStatusData: %q", i, f)
		}
	}
}

func TestCapStatusDataKeepsNewestPerSection(t *testing.T) {
	seq := func(n int) []string {
		var out []string
		for i := 0; i < n; i++ {
			out = append(out, fmt.Sprintf("item %d", i))
		}
		return out
	}
	d := statusdata.StatusData{
		Context: seq(maxContextLines + 2),
		Contributions: []statusdata.Contribution{
			{Decision: "d0"}, {Decision: "d1"}, {Decision: "d2"}, {Decision: "d3"},
		},
		Consequences: []statusdata.Consequence{
			{Next: "n0"}, {Next: "n1"}, {Next: "n2"},
		},
	}
	got := capStatusData(d)

	if n := len(got.Context); n != maxContextLines {
		t.Errorf("Context has %d entries, want %d", n, maxContextLines)
	}
	if n := len(got.Contributions); n != maxContributions {
		t.Errorf("Contributions has %d entries, want %d", n, maxContributions)
	}
	if last := got.Contributions[len(got.Contributions)-1].Decision; last != "d3" {
		t.Errorf("Contributions dropped the newest entry, got last=%q want %q", last, "d3")
	}
	if n := len(got.Consequences); n != maxConsequences {
		t.Errorf("Consequences has %d entries, want %d", n, maxConsequences)
	}
	if last := got.Consequences[len(got.Consequences)-1].Next; last != "n2" {
		t.Errorf("Consequences dropped the newest entry, got last=%q want %q", last, "n2")
	}
}

func TestCapStatusDataLeavesShortDataUntouched(t *testing.T) {
	d := statusdata.StatusData{
		Context:       []string{"one context line"},
		Contributions: []statusdata.Contribution{{Decision: "only decision"}},
		Consequences:  []statusdata.Consequence{{Next: "only next"}},
	}
	got := capStatusData(d)
	if len(got.Context) != 1 || len(got.Contributions) != 1 || len(got.Consequences) != 1 {
		t.Errorf("capStatusData shortened data that was already under every cap: %+v", got)
	}
}

func TestPruneInputKeepsPunctuationLiteral(t *testing.T) {
	in := `{"context":["a -> b & c <= d","2","3","4","5","6","7"]}`
	got, changed, err := pruneInput([]byte(in))
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	s := string(got)
	for _, esc := range []string{"\\u003c", "\\u003e", "\\u0026"} {
		if strings.Contains(s, esc) {
			t.Errorf("HTML-escaped punctuation (found %s): %s", esc, s)
		}
	}
}

// renderIn runs Main on a status-input.json written into a fresh directory
// and returns the directory.
func renderIn(t *testing.T, input string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile("status-input.json", []byte(input), 0o640); err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	if code := Main([]string{"-out", "status.txt", "status-input.json"}, nil, io.Discard, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	return dir
}

func TestRenderLeavesInputAloneWhenNoCapRemovedAnything(t *testing.T) {
	in := `{"context":["a"],   "x_unknown": {"k": 1},"contributions":[],"consequences":[]}`
	dir := renderIn(t, in)
	b, _ := os.ReadFile(filepath.Join(dir, "status-input.json"))
	if string(b) != in {
		t.Errorf("input was rewritten:\n%s", b)
	}
}

func TestRenderPruneKeepsUnknownFieldsAndEmptyArrays(t *testing.T) {
	in := `{"note":"mine","context":["1","2","3","4","5","6","7","8"],"contributions":[],` +
		`"consequences":[{"next":"n","leads_to":"l","extra":{"a":1}}],"tail":[1,2]}`
	dir := renderIn(t, in)
	b, _ := os.ReadFile(filepath.Join(dir, "status-input.json"))
	var got map[string]json.RawMessage
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if string(got["note"]) != `"mine"` || len(got["tail"]) == 0 {
		t.Errorf("top-level unknown fields lost: %s", b)
	}
	if strings.Contains(string(b), `"1"`) || !strings.Contains(string(b), `"8"`) {
		t.Errorf("context not cut to the newest: %s", b)
	}
	if !strings.Contains(string(b), `"contributions": []`) || strings.Contains(string(b), "null") {
		t.Errorf("empty array changed: %s", b)
	}
	if !strings.Contains(string(b), `"extra"`) {
		t.Errorf("per-entry unknown field lost: %s", b)
	}
	if strings.Index(string(b), `"note"`) > strings.Index(string(b), `"context"`) {
		t.Errorf("key order changed: %s", b)
	}
}

func TestRenderKeepsExpiredConsequenceInFileButHidesIt(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	in := `{"context":["a"],"consequences":[{"next":"old goal","leads_to":"x"}]}`
	_ = os.WriteFile("status-input.json", []byte(in), 0o644)
	tc, _ := json.Marshal(toolCount{Goal: "old goal", Count: expireAfterCalls + 5, Since: 1})
	_ = os.WriteFile(toolCountFile, tc, 0o644)
	if code := Main([]string{"-out", "status.txt", "status-input.json"}, nil, io.Discard, io.Discard); code != 0 {
		t.Fatal(code)
	}
	st, _ := os.ReadFile("status.txt")
	if strings.Contains(string(st), "old goal") {
		t.Errorf("expired consequence still in view: %s", st)
	}
	b, _ := os.ReadFile("status-input.json")
	if string(b) != in {
		t.Errorf("file changed: %s", b)
	}
}

func TestRenderPruneWritesThroughSymlinkKeepingMode(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	real := filepath.Join(dir, "real.json")
	_ = os.WriteFile(real, []byte(`{"context":["1","2","3","4","5","6","7"]}`), 0o640)
	if err := os.Symlink(real, "status-input.json"); err != nil {
		t.Skip(err)
	}
	if code := Main([]string{"-out", "status.txt", "status-input.json"}, nil, io.Discard, io.Discard); code != 0 {
		t.Fatal(code)
	}
	if fi, err := os.Lstat("status-input.json"); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("symlink replaced: %v", err)
	}
	fi, _ := os.Stat(real)
	if fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v, want 0640", fi.Mode().Perm())
	}
	b, _ := os.ReadFile(real)
	if strings.Contains(string(b), `"1"`) {
		t.Errorf("target not pruned: %s", b)
	}
}

func TestRenderNoArgsAtTerminalUsesDefaultFiles(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	_ = os.WriteFile("status-input.json", []byte(`{"context":["hello there"]}`), 0o644)
	tty, err := os.Open("/dev/null") // a character device, like a terminal
	if err != nil {
		t.Skip(err)
	}
	defer func() { _ = tty.Close() }()
	var out strings.Builder
	if code := Main(nil, tty, &out, io.Discard); code != 0 {
		t.Fatalf("exit %d", code)
	}
	st, _ := os.ReadFile("status.txt")
	if !strings.Contains(string(st), "hello there") {
		t.Errorf("status.txt = %q", st)
	}
}

func TestJoinTruncatedCapsAtMaxItems(t *testing.T) {
	var items []string
	for i := 0; i < 5; i++ {
		items = append(items, fmt.Sprintf("f%d", i))
	}
	got := joinTruncated(items, 3, 20)
	want := "f0; f1; f2"
	if got != want {
		t.Errorf("joinTruncated = %q, want %q", got, want)
	}
}

func TestJoinTruncatedLeavesShortItemsUntouched(t *testing.T) {
	items := []string{"a short one", "another short one"}
	if got := joinTruncated(items, 3, 20); got != "a short one; another short one" {
		t.Errorf("joinTruncated(%v) = %q, want %q", items, got, "a short one; another short one")
	}
}

func TestJoinTruncatedCutsEachItemIndividuallyNotTheJoinedBlob(t *testing.T) {
	// Truncating each item on its own means a short later item survives
	// intact however long an earlier one runs.
	long := strings.Repeat("word ", 30) + "end"
	items := []string{long, "short survivor"}
	got := joinTruncated(items, 2, 10)
	if !strings.Contains(got, "short survivor") {
		t.Errorf("joinTruncated(%v) = %q, second item should survive intact", items, got)
	}
}

func TestTruncateWordsBackstopsUnspacedText(t *testing.T) {
	// A single whitespace-free run (CJK prose doesn't use inter-word
	// spaces the way Latin scripts do; a long URL is the Latin
	// equivalent) is one "word" by strings.Fields' definition, so the
	// word-count cap alone never fires on it.
	long := strings.Repeat("日", 300)
	got := truncateWords(long, maxLineWords)
	if n := utf8.RuneCountInString(got); n > maxLineChars {
		t.Errorf("truncateWords left %d runes, want <= %d", n, maxLineChars)
	}
	if !strings.HasSuffix(got, "…") {
		t.Errorf("truncated unspaced text should end with an ellipsis, got %q", got)
	}
}

func TestTruncateWordsLeavesShortTextUntouched(t *testing.T) {
	in := "a short line well under both caps"
	if got := truncateWords(in, maxLineWords); got != in {
		t.Errorf("truncateWords(%q) = %q, want unchanged", in, got)
	}
}

func TestTruncateWordsEscapesMarkdownStructuralCharacters(t *testing.T) {
	// An unmatched backtick or a run of asterisks/underscores in
	// Claude-authored free text can open a code span or emphasis run that
	// swallows everything after it once this lands in a real markdown
	// transcript -- these three characters must come out escaped.
	in := "run `render-status` with *any* flag, e.g. --dry_run"
	got := truncateWords(in, maxLineWords)
	want := "run \\`render-status\\` with \\*any\\* flag, e.g. --dry\\_run"
	if got != want {
		t.Errorf("truncateWords(%q) = %q, want %q", in, got, want)
	}
}

func TestRenderLegacyInputWithRemovedKeys(t *testing.T) {
	old := `{
  "drivers": ["ship by EOD"],
  "constraints": ["license blocks us"],
  "chains": [{"label": "c", "steps": ["a", "b", "c"]}],
  "context": ["a settled fact"],
  "contributions": [{"decision": "keep it", "pushing": ["p"], "constraining": ["q"], "durability": "durable"}],
  "consequences": [{"next": "do the thing", "leads_to": "done"}]
}`
	var d statusdata.StatusData
	if err := json.Unmarshal([]byte(old), &d); err != nil {
		t.Fatalf("old input with removed keys failed to load: %v", err)
	}
	out, err := render(d, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"a settled fact", "keep it", "do the thing"} {
		if !strings.Contains(out, want) {
			t.Errorf("render missing %q:\n%s", want, out)
		}
	}
	for _, gone := range []string{"ship by EOD", "license blocks us", "⛓"} {
		if strings.Contains(out, gone) {
			t.Errorf("render still shows removed content %q:\n%s", gone, out)
		}
	}
}

func TestRenderNoArgsUsesFileEvenWithAPipeThatNeverCloses(t *testing.T) {
	t.Chdir(t.TempDir())
	_ = os.WriteFile("status-input.json", []byte(`{"context":["from the file"]}`), 0o644)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	done := make(chan int, 1)
	go func() { done <- Main(nil, r, io.Discard, io.Discard) }()
	select {
	case code := <-done:
		if st, _ := os.ReadFile("status.txt"); code != 0 || !strings.Contains(string(st), "from the file") {
			t.Fatalf("exit %d, status.txt %q", code, st)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("render waited on stdin although status-input.json exists")
	}
}

func TestRenderStdinOnlyWhenAskedOrNoFile(t *testing.T) {
	t.Chdir(t.TempDir())
	var out strings.Builder
	if code := Main(nil, strings.NewReader(`{"context":["piped"]}`), &out, io.Discard); code != 0 || !strings.Contains(out.String(), "piped") {
		t.Fatalf("no file, piped: exit %d %q", code, out.String())
	}
	_ = os.WriteFile("status-input.json", []byte(`{"context":["file"]}`), 0o644)
	out.Reset()
	if code := Main([]string{"-"}, strings.NewReader(`{"context":["piped"]}`), &out, io.Discard); code != 0 || !strings.Contains(out.String(), "piped") {
		t.Fatalf("-: exit %d %q", code, out.String())
	}
}

func TestRenderStdinGivesUpOnAPipeThatNeverCloses(t *testing.T) {
	t.Chdir(t.TempDir())
	old := stdinpkg.User
	stdinpkg.User = 100 * time.Millisecond
	defer func() { stdinpkg.User = old }()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close(); _ = w.Close() }()
	var errb strings.Builder
	if code := Main([]string{"-"}, r, io.Discard, &errb); code != 1 || !strings.Contains(errb.String(), "read stdin: no input before the deadline") {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
}

// -dir names where the tally file lives, so the Stop hook can render for a
// project the process is not standing in.
func TestDirFlagLocatesTheTallyFile(t *testing.T) {
	proj, elsewhere := t.TempDir(), t.TempDir()
	t.Chdir(elsewhere)
	in := filepath.Join(proj, "status-input.json")
	if err := os.WriteFile(in, []byte(`{"context":["a"],"consequences":[{"next":"ship it","leads_to":"done"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tally := filepath.Join(proj, toolCountFile)
	since := time.Now().Add(-10 * time.Minute).Unix()
	if err := os.WriteFile(tally, []byte(fmt.Sprintf(`{"goal":"ship it","count":12,"since":%d}`, since)), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := Main([]string{"-dir", proj, in}, nil, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "12 calls") {
		t.Errorf("tally in -dir not shown:\n%s", out.String())
	}
	// A new goal resets the tally in -dir, and nothing lands in the cwd.
	if err := os.WriteFile(in, []byte(`{"context":["a"],"consequences":[{"next":"another goal","leads_to":"done"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Main([]string{"-dir", proj, in}, nil, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	b, _ := os.ReadFile(tally)
	if !strings.Contains(string(b), `"goal":"another goal"`) {
		t.Errorf("tally not reset in -dir: %s", b)
	}
	if es, _ := os.ReadDir(elsewhere); len(es) != 0 {
		t.Errorf("render wrote into the working directory: %v", es)
	}
}

// The Stop hook renders every turn, so the header must date the content, not
// the render: old content under a fresh time reads as this turn's report.
func TestHeaderDatesTheInputFile(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "status-input.json")
	if err := os.WriteFile(in, []byte(`{"context":["a"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	written := time.Now().Add(-72 * time.Hour)
	if err := os.Chtimes(in, written, written); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := Main([]string{"-dir", dir, in}, nil, &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if want := "updated " + written.Format("2006-01-02 15:04:05") + "\n"; !strings.Contains(out.String(), want) {
		t.Errorf("missing %q in:\n%s", want, out.String())
	}
}

func TestFormatWritten(t *testing.T) {
	now := time.Date(2030, 5, 2, 0, 10, 0, 0, time.UTC)
	for _, c := range []struct {
		written time.Time
		want    string
	}{
		{now.Add(-5 * time.Minute), "00:05:00"},
		{now.Add(-20 * time.Minute), "2030-05-01 23:50:00"},
		{now.Add(-5 * time.Minute).In(time.FixedZone("west", -8*3600)), "00:05:00"},
	} {
		if got := formatWritten(c.written, now); got != c.want {
			t.Errorf("formatWritten(%v) = %q, want %q", c.written, got, c.want)
		}
	}
}
