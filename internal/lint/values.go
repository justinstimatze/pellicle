package lint

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/justinstimatze/pellicle/internal/statusdata"
	"github.com/justinstimatze/pellicle/internal/values"
)

// citation is a factor that names a standing value the way the injected
// instructions ask: "<value name>: took X over Y".
var citation = regexp.MustCompile(`(?i)^\s*([^:]{2,80}?)\s*:\s*took\b.*\bover\b`)

// Values checks every value citation in the Contributions against the
// values file: the name must be one of the person's values, and the
// citation must be its list's first factor, the only one render shows. No
// values file means nothing to check.
func Values(path, valuesPath string) ([]Over, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var d statusdata.StatusData
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	items, err := values.Load(valuesPath)
	if err != nil || len(items) == 0 {
		return nil, err
	}
	var out []Over
	check := func(label string, list []string) {
		for j, f := range list {
			m := citation.FindStringSubmatch(f)
			if m == nil {
				continue
			}
			l := fmt.Sprintf("%s[%d]", label, j)
			name := strings.TrimSpace(m[1])
			if !known(items, name) {
				out = append(out, Over{l, fmt.Sprintf("%s: cites %q, which is not one of the values in %s (closest: %q)", l, name, valuesPath, closest(items, name))})
			} else if j > 0 {
				out = append(out, Over{l, fmt.Sprintf("%s: cites %q but only the first factor is shown; move it to %s[0]", l, name, label)})
			}
		}
	}
	for i, c := range d.Contributions {
		check(fmt.Sprintf("contributions[%d].pushing", i), c.Pushing)
		check(fmt.Sprintf("contributions[%d].constraining", i), c.Constraining)
	}
	return out, nil
}

func known(items []values.Item, name string) bool {
	for _, it := range items {
		if strings.EqualFold(it.Name, name) {
			return true
		}
	}
	return false
}

// closest is the value sharing the most words with name.
func closest(items []values.Item, name string) string {
	words := strings.Fields(strings.ToLower(name))
	best, score := items[0].Name, -1
	for _, it := range items {
		n := 0
		for _, w := range strings.Fields(strings.ToLower(it.Name)) {
			for _, x := range words {
				if w == x {
					n++
				}
			}
		}
		if n > score {
			best, score = it.Name, n
		}
	}
	return best
}
