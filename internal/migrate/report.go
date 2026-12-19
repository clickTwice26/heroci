package migrate

import (
	"fmt"
	"io"
	"strings"
)

// Kind says what happened to one part of a workflow.
type Kind string

// The kinds, from no work to most work.
const (
	Converted Kind = "converted" // means the same in hero.yml
	Mapped    Kind = "mapped"    // works differently in heroci; Why says how
	Manual    Kind = "manual"    // a person must finish it; Doc says how
)

// Item is one entry of the report.
type Item struct {
	Kind  Kind   `json:"kind"`
	Where string `json:"where"` // e.g. "ci.yml jobs.test steps[2]"
	What  string `json:"what"`
	Why   string `json:"why,omitempty"`
	Doc   string `json:"doc,omitempty"` // a docs page explaining the heroci way
}

// Report lists what happened to every part of the workflows, in order.
type Report struct {
	Items []Item `json:"items"`
}

// Count returns how many items are of kind.
func (r *Report) Count(kind Kind) int {
	n := 0
	for _, it := range r.Items {
		if it.Kind == kind {
			n++
		}
	}
	return n
}

// WriteText prints the report for people: manual work first, as that is
// what needs reading, then what was mapped, then a count of the rest.
func (r *Report) WriteText(w io.Writer) error {
	var b strings.Builder
	for _, section := range []struct {
		kind  Kind
		title string
	}{
		{Manual, "Needs your attention"},
		{Mapped, "Mapped to the heroci way"},
		{Converted, "Converted one to one"},
	} {
		if r.Count(section.kind) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%s (%d):\n", section.title, r.Count(section.kind))
		for _, it := range r.Items {
			if it.Kind == section.kind {
				writeItem(&b, it)
			}
		}
		b.WriteString("\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func writeItem(b *strings.Builder, it Item) {
	fmt.Fprintf(b, "  %s: %s\n", it.Where, it.What)
	if it.Why != "" {
		fmt.Fprintf(b, "      %s\n", it.Why)
	}
	if it.Doc != "" {
		fmt.Fprintf(b, "      see %s\n", it.Doc)
	}
}

// docsPage is the migration guide; each anchor is one of its sections.
const docsPage = "https://heroci.dev/docs/migrate"

// Sections of the migration guide that report items point at.
const (
	docTriggers    = docsPage + "#triggers"
	docExpressions = docsPage + "#expressions"
	docActions     = docsPage + "#actions"
	docOIDC        = docsPage + "#cloud-logins-oidc"
	docMatrix      = docsPage + "#matrix-containers-and-services"
	docOutputs     = docsPage + "#outputs-and-files-between-jobs"
	docDeploys     = docsPage + "#environments-and-deploys"
	docRunners     = docsPage + "#runners"
	docShell       = docsPage + "#shells"
	docSecrets     = docsPage + "#secrets"
	docOther       = docsPage + "#other-settings"
)

// docAnchors lists every section linked from the report, so a test can
// check the guide has them all.
var docAnchors = []string{
	docTriggers, docExpressions, docActions, docMatrix, docOutputs,
	docDeploys, docRunners, docShell, docSecrets, docOther,
}
