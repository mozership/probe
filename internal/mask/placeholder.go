package mask

import (
	"regexp"
	"strings"
)

// redactedValue replaces the value of a header that carries credentials.
const redactedValue = "<redacted>"

// secretPrefix starts what a secret value is replaced by, <secret:NAME>.
const secretPrefix = "<secret:"

// Placeholder matches what a Masker writes in place of a value it hides:
// <secret:NAME> for a secret of the workflow, NAME as the workflow lists
// it, and <redacted> for a credential it learned. A Masker writes NAME as
// it is, so the placeholder of a name with <, > or a line break in it,
// which an environment variable can hardly be given, is not matched, or
// matched in part.
var Placeholder = regexp.MustCompile(regexp.QuoteMeta(redactedValue) + "|" + regexp.QuoteMeta(secretPrefix) + `[^<>\n]+>`)

// Hides reports whether s holds what a masker writes in place of a value it
// hides: a secret's label, or what a credential is shown as.
func Hides(s string) bool {
	return strings.Contains(s, secretPrefix) || strings.Contains(s, redactedValue)
}
