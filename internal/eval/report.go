package eval

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/cferrante/conversation-handoff/internal/ai"
)

// Report is one model's evaluation.
type Report struct {
	Model    string
	Date     time.Time
	Platform string
	Results  []Result
}

// MeetsBar says whether enough cases of every kind passed for the model to be suggested.
func (r Report) MeetsBar() bool {
	for _, k := range Kinds {
		if passed, of := r.score(k); of == 0 || passed < needed(k, of) {
			return false
		}
	}
	return true
}

// Passed is how many cases passed, of how many.
func (r Report) Passed() (passed, of int) { return r.score(Kinds...) }

func (r Report) score(kinds ...Kind) (passed, of int) {
	for _, res := range r.Results {
		if slices.Contains(kinds, res.Case.Kind) {
			of++
			if res.OK() {
				passed++
			}
		}
	}
	return passed, of
}

const intro = `# Evaluation

How often each model answered as it should, newest run of each model only. ` + "`make eval`" + ` writes this
file; it isn't edited by hand.

Each case is one customer's messages to a made-up brand, in
[cases.json](../internal/eval/cases.json) with the brand's facts. It is played three times through
the same word rules and model client the worker uses, and marked by code. It passes only if all
three runs do. The bar: every case must pass, except that two of the covered ones may miss.

The cases compare models and versions of the instructions. They don't predict real traffic, and the
times hold only for the machine they were measured on.

| Model | Run on | Cases passed | Meets the bar | Median answer | Slowest answer | Tokens read, written |
|---|---|---|---|---|---|---|
`

const rowStart, sectionStart = "| [`", "\n## `"

// Save writes the report to the file at path, in place of the same model's last one. Every other
// model's row and section stay as they are.
func (r Report) Save(path string) error {
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("eval: read the last results: %w", err)
	}
	head, sections, _ := strings.Cut(string(old), sectionStart)
	var rows []string
	for _, line := range strings.Split(head, "\n") {
		if strings.HasPrefix(line, rowStart) {
			rows = append(rows, line)
		}
	}
	var bodies []string
	if sections != "" {
		bodies = strings.Split(strings.TrimRight(sections, "\n"), sectionStart)
		for i := range bodies {
			bodies[i] = strings.TrimRight(bodies[i], "\n")
		}
	}
	rows = replace(rows, rowStart+r.Model+"`]", r.row())
	bodies = replace(bodies, r.Model+"`\n", r.section())

	out := intro + strings.Join(rows, "\n") + "\n"
	for _, b := range bodies {
		out += sectionStart + b + "\n"
	}
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		return fmt.Errorf("eval: write the results: %w", err)
	}
	return nil
}

// replace puts text in the place of the one in list that starts with start, or last.
func replace(list []string, start, text string) []string {
	for i := range list {
		if strings.HasPrefix(list[i], start) {
			list[i] = text
			return list
		}
	}
	return append(list, text)
}

func (r Report) row() string {
	passed, of := r.Passed()
	median, slowest := r.times()
	read, written := show(r.tokens())
	tokens := read
	if read != written {
		tokens = read + ", " + written
	}
	return fmt.Sprintf("%s%s`](#%s) | %s | %d of %d | %s | %s | %s | %s |", rowStart, r.Model, anchor(r.Model),
		r.Date.Format(time.DateOnly), passed, of, yesNo(r.MeetsBar()), median, slowest, tokens)
}

// section is the model's part of the file, from after "## `" to its last line.
func (r Report) section() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s`\n\nRun on %s, on %s.\n\n", r.Model, r.Date.Format(time.DateOnly), r.Platform)
	b.WriteString("| Kind of case | Passed | Needed |\n|---|---|---|\n")
	for _, k := range Kinds {
		passed, of := r.score(k)
		fmt.Fprintf(&b, "| %s | %d of %d | %d |\n", k, passed, of, needed(k, of))
	}
	median, slowest := r.times()
	read, written := show(r.tokens())
	fmt.Fprintf(&b, "\n| All its calls | |\n|---|---|\n| Median answer | %s |\n| Slowest answer | %s |\n| Tokens read | %s |\n| Tokens written | %s |\n",
		median, slowest, read, written)
	b.WriteString("\n| Case | The customer's messages | Runs passed | Reply | What was wrong | Tokens read, 3 runs | Tokens written, 3 runs |\n|---|---|---|---|---|---|---|\n")
	for _, res := range r.Results {
		reply := res.Reply
		if reply == "" && res.OK() {
			reply = "handed to a person"
		}
		read, written := show(res.Tokens)
		fmt.Fprintf(&b, "| %s | %s | %d of %d | %s | %s | %s | %s |\n", res.Case.ID, cell(strings.Join(res.Case.Messages, " / ")),
			res.Passed, Runs, cell(reply), cell(res.Why), read, written)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r Report) tokens() ai.Tokens {
	sum := ai.Tokens{Reported: len(r.Results) > 0}
	for _, res := range r.Results {
		sum.Read += res.Tokens.Read
		sum.Written += res.Tokens.Written
		sum.Reported = sum.Reported && res.Tokens.Reported
	}
	return sum
}

// times are the median and the longest of every call. The first call may include loading the
// model.
func (r Report) times() (median, slowest string) {
	var all []time.Duration
	for _, res := range r.Results {
		all = append(all, res.Took...)
	}
	if len(all) == 0 {
		return "none", "none"
	}
	slices.Sort(all)
	seconds := func(d time.Duration) string { return fmt.Sprintf("%.1f s", d.Seconds()) }
	return seconds(all[len(all)/2]), seconds(all[len(all)-1])
}

// show gives token counts for a table. A count that is missing is never shown as a number.
func show(t ai.Tokens) (read, written string) {
	if !t.Reported {
		return "not reported", "not reported"
	}
	return thousands(t.Read), thousands(t.Written)
}

func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func yesNo(b bool) string {
	if b {
		return "Yes"
	}
	return "No"
}

// cell makes text safe for one cell of a table.
func cell(text string) string {
	return strings.ReplaceAll(strings.Join(strings.Fields(text), " "), "|", `\|`)
}

// anchor is the link GitHub gives a heading.
func anchor(heading string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			return unicode.ToLower(r)
		case r == ' ':
			return '-'
		}
		return -1
	}, heading)
}
