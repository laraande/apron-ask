package answer

import (
	"regexp"
	"strings"

	"github.com/laraande/apron-ask/internal/sources"
)

const (
	// linksHead is the line over the links that the bot puts under an
	// answer.
	linksHead = "On GitHub:"
	// maxLinks bounds how many there are.
	maxLinks = 8
	// linksNote tells the model of them, in the part of the prompt that
	// says what the bot is.
	linksNote = "Where a reference of yours can be read on GitHub, apron-ask lists a link to it under your answer. " +
		"So write your references as the rules say, and no links of your own; asked for a link to code, give the reference.\n\n"
)

// theLinks matches the list that linked puts under an answer: the line
// over it, and then nothing but links to GitHub, to the end.
var theLinks = regexp.MustCompile(`\n\n` + regexp.QuoteMeta(linksHead) + `(?:\n- \[[^\]\n]+\]\(https://github\.com/[^)\s]+\))+\s*$`)

// linked returns an answer with a list under it of where its references
// can be read on GitHub: a link for each reference that is there, and one
// for those to lines of a file that are near each other (sources.Joined).
// A file comes where the answer first names it. An answer with no such
// reference is returned as it is.
//
// The list is the bot's and not the model's: each address is made by the
// sources from a reference they have checked (sources.Web), so a link
// goes to GitHub whatever the answer says, and Scrub, which is for what
// the model wrote, has no part in it.
func linked(text string, src *sources.Set, cites []sources.Cite) string {
	var list strings.Builder
	n := 0
	for _, ref := range sources.Joined(cites) {
		if n == maxLinks {
			break
		}
		// Nothing shaped like a token is posted, not even as a file's name.
		if address := src.Web(ref); address != "" && !secret.MatchString(ref+" "+address) {
			list.WriteString("\n- [" + ref + "](" + address + ")")
			n++
		}
	}
	if n == 0 {
		return text
	}
	return text + "\n\n" + linksHead + list.String()
}

// Unlinked returns an answer without the list of links that the bot put
// under it: what the model wrote, which is what goes back to the model as
// an earlier turn.
func Unlinked(text string) string {
	return theLinks.ReplaceAllString(text, "")
}
