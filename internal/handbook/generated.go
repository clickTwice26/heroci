package handbook

import (
	"fmt"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// ErrorsPage documents every error code, generated from errcode's table so
// it can never miss one.
func ErrorsPage() Page {
	var b strings.Builder
	b.WriteString("# Error codes\n\nEvery error heroci shows has a stable code. ")
	b.WriteString("`hero explain <code>` prints the same help in the terminal.\n")
	for _, info := range errcode.All() {
		fmt.Fprintf(&b, "\n## %s\n\n**%s.** %s\n", info.Code, info.Title, info.Help)
	}
	p, _ := NewPage("errors", b.String()) // the title above is valid
	return p
}
