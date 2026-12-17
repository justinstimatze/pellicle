// Package statusdata defines the schema of status-input.json. It is shared
// by `pellicle status render` and `pellicle status lint` so the two agree on
// field names, shapes and the word budget.
package statusdata

// Contribution is one decision with the factors pushing toward it and the
// factors constraining it.
type Contribution struct {
	Decision string `json:"decision"`
	// Pushing lists the specific factors driving toward this decision. Each
	// should be a fact a later reader could check. Only the first renders;
	// the rest are dropped whole.
	Pushing []string `json:"pushing"`
	// Constraining lists the specific factors bounding or limiting the
	// decision: what it traded off against, what makes it fragile.
	Constraining []string `json:"constraining"`
	Durability   string   `json:"durability"` // "provisional" or "durable"
}

// Consequence is a next/leads_to pair -- one forward hop.
type Consequence struct {
	Next    string `json:"next"`
	LeadsTo string `json:"leads_to"`
	// Risky flags a next action as high-stakes or hard to reverse. It renders
	// as ⚠ instead of ☐.
	Risky bool `json:"risky,omitempty"`
	// RiskyCommand is a literal substring (not a regex) of the one shell
	// command a risky Consequence maps to, such as "push --force". Render
	// never displays it; `pellicle hook bash-gate` reads it from
	// status-input.json and escalates a matching Bash call to a permission
	// prompt. It only matters alongside Risky.
	RiskyCommand string `json:"risky_command,omitempty"`
}

// MaxFieldWords is the word budget for a single clause-shaped field (a
// Context line, a Contribution's decision or kept factor, a Consequence's
// next or leads_to). Render truncates past it and `pellicle status lint`
// reports it.
const MaxFieldWords = 20

// StatusData is status-input.json's top-level shape.
type StatusData struct {
	Context       []string       `json:"context"`
	Contributions []Contribution `json:"contributions"`
	Consequences  []Consequence  `json:"consequences"`
}

// How many of the newest entries render shows from each section. Validation
// and render share them so they agree on which entries count.
const (
	MaxContext       = 6
	MaxContributions = 3
	MaxConsequences  = 2
)
