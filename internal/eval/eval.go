// Package eval asks the bot a set of questions whose right answers are
// known, and says which answers lack what they must have. It is run after
// a change to the prompt, the model or the sources, to see that the
// answers that were good still are.
package eval

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/laraande/apron-ask/internal/answer"
)

// Case is one question, and what a right answer to it has.
type Case struct {
	// Ask is the question. With Follow, it is asked first, and Follow is
	// asked after its answer, as in a thread: the answer to Follow is the
	// one that is checked.
	Ask    string `toml:"ask"`
	Follow string `toml:"follow"`
	// Must are regular expressions the answer must match, each of them,
	// and MustNot those it must not. Case is ignored.
	Must    []string `toml:"must"`
	MustNot []string `toml:"must_not"`
	// Cite are the starts of paths the answer must refer to, such as
	// "tui-docs/KEYS.md". An answer must have a reference, and every
	// reference must point at lines that exist, unless NoCite is set.
	Cite   []string `toml:"cite"`
	NoCite bool     `toml:"no_cite"`
	// MaxCalls, if set, is the most requests to the model the answer may
	// take, and MaxWords the most words the answer may have, not counting
	// the links the bot lists under it.
	MaxCalls int `toml:"max_calls"`
	MaxWords int `toml:"max_words"`

	// The next are for a room where people also talk to each other. Said
	// is what was said there before the message that is checked, oldest
	// first, each as "who: text": who is a user_id, or "you" for the bot.
	// As is the user_id the message is asked as; "eval" when not set.
	Said []string `toml:"said"`
	// Linked are the messages that the Apron links of the message that is
	// checked point to, in the order of the links, each as "who: text",
	// or as "unread: why" for one the bot did not read.
	Linked []string `toml:"linked"`
	// LinkedBefore are the messages that the links of the first message
	// of a case with a follow-up point to, written as Linked is. They are
	// given with the first message, and again with the follow-up, as what
	// an earlier message of the conversation linked to.
	LinkedBefore []string `toml:"linked_before"`
	As           string   `toml:"as"`
	// Unsure asks the message that is checked as one that may not be for
	// the bot. Pass says that passing on it is right, and nothing else
	// is then looked at; without Pass, passing on it is wrong.
	Unsure bool `toml:"unsure"`
	Pass   bool `toml:"pass"`
}

// said is the room's talk of a case, and whether each line names who
// said it.
// Only is the cases whose question, or follow-up, has text in it, without
// regard to case: for asking one again after a change.
func Only(cases []Case, text string) []Case {
	text = strings.ToLower(text)
	var chosen []Case
	for _, c := range cases {
		if strings.Contains(strings.ToLower(c.Ask), text) || strings.Contains(strings.ToLower(c.Follow), text) {
			chosen = append(chosen, c)
		}
	}
	return chosen
}

func (c Case) linked() ([]answer.Linked, bool) { return links(c.Linked) }

func (c Case) linkedBefore() ([]answer.Linked, bool) { return links(c.LinkedBefore) }

func links(lines []string) ([]answer.Linked, bool) {
	var found []answer.Linked
	for _, line := range lines {
		who, text, ok := strings.Cut(line, ": ")
		switch {
		case !ok || strings.TrimSpace(who) == "" || strings.ContainsAny(who, " \t"):
			return nil, false
		case who == "unread":
			found = append(found, answer.Linked{Unread: text})
		default:
			found = append(found, answer.Linked{By: who, Bot: who == "you", Text: text})
		}
	}
	return found, true
}

func (c Case) said() ([]answer.Said, bool) {
	var lines []answer.Said
	for _, line := range c.Said {
		who, text, ok := strings.Cut(line, ": ")
		if !ok || strings.TrimSpace(who) == "" || strings.ContainsAny(who, " \t") {
			return nil, false
		}
		lines = append(lines, answer.Said{By: who, Bot: who == "you", Text: text})
	}
	return lines, true
}

// Load reads the cases of a file.
func Load(path string) ([]Case, error) {
	var file struct {
		Case []Case `toml:"case"`
	}
	meta, err := toml.DecodeFile(path, &file)
	if err != nil {
		return nil, fmt.Errorf("eval: %w", err)
	}
	if undecoded := meta.Undecoded(); len(undecoded) > 0 {
		return nil, fmt.Errorf("eval: %s: unknown key %s", path, undecoded[0])
	}
	if len(file.Case) == 0 {
		return nil, fmt.Errorf("eval: %s has no [[case]]", path)
	}
	for i, c := range file.Case {
		if strings.TrimSpace(c.Ask) == "" {
			return nil, fmt.Errorf("eval: case %d has no ask", i+1)
		}
		if _, ok := c.said(); !ok {
			return nil, fmt.Errorf("eval: case %d (%s): each line of said is \"who: text\"", i+1, c.Ask)
		}
		if _, ok := c.linked(); !ok {
			return nil, fmt.Errorf("eval: case %d (%s): each line of linked is \"who: text\" or \"unread: why\"", i+1, c.Ask)
		}
		if _, ok := c.linkedBefore(); !ok || len(c.LinkedBefore) > 0 && c.Follow == "" {
			return nil, fmt.Errorf("eval: case %d (%s): linked_before is for a case with a follow-up, each line \"who: text\" or \"unread: why\"", i+1, c.Ask)
		}
		if c.Pass && !c.Unsure {
			return nil, fmt.Errorf("eval: case %d (%s): only a message asked as unsure can be passed on", i+1, c.Ask)
		}
		for _, p := range append(append([]string{}, c.Must...), c.MustNot...) {
			if _, err := regexp.Compile("(?is)" + p); err != nil {
				return nil, fmt.Errorf("eval: case %d (%s): %q is not a regular expression", i+1, c.Ask, p)
			}
		}
	}
	return file.Case, nil
}

// Outcome is how one case went.
type Outcome struct {
	Case     Case
	Answer   string
	Problems []string
	Calls    int
	USD      float64
	Seconds  float64
}

// Check returns what is wrong with an answer to a case, nothing when it
// is right.
func Check(c Case, result answer.Result) []string {
	switch {
	case c.Pass && result.Pass:
		return nil
	case c.Pass:
		return []string{"answered a message that was not for the bot"}
	case result.Pass:
		return []string{"passed on a message that was for the bot"}
	}
	var problems []string
	for _, p := range c.Must {
		if !regexp.MustCompile("(?is)" + p).MatchString(result.Text) {
			problems = append(problems, fmt.Sprintf("lacks /%s/", p))
		}
	}
	for _, p := range c.MustNot {
		if found := regexp.MustCompile("(?is)" + p).FindString(result.Text); found != "" {
			problems = append(problems, fmt.Sprintf("has /%s/: %q", p, found))
		}
	}
	var refs []string
	if result.Trace != nil {
		for _, cite := range result.Trace.Citations {
			refs = append(refs, cite.Ref)
			if !cite.OK {
				problems = append(problems, fmt.Sprintf("refers to %s, which is not there: %s", cite.Ref, cite.Why))
			}
		}
	}
	if !c.NoCite && len(refs) == 0 {
		problems = append(problems, "has no reference")
	}
	for _, want := range c.Cite {
		found := false
		for _, ref := range refs {
			found = found || strings.HasPrefix(ref, want)
		}
		if !found {
			problems = append(problems, "has no reference to "+want)
		}
	}
	if result.Report != nil && c.MaxCalls > 0 && result.Report.Calls > c.MaxCalls {
		problems = append(problems, fmt.Sprintf("took %d requests, over %d", result.Report.Calls, c.MaxCalls))
	}
	if words := len(strings.Fields(answer.Unlinked(result.Text))); c.MaxWords > 0 && words > c.MaxWords {
		problems = append(problems, fmt.Sprintf("has %d words, over %d", words, c.MaxWords))
	}
	return problems
}

// Run asks each case and writes how it went, one line each, with the
// answer under one that failed.
func Run(ctx context.Context, a answer.Answerer, cases []Case, w io.Writer) []Outcome {
	var outcomes []Outcome
	failed, usd := 0, 0.0
	for _, c := range cases {
		if ctx.Err() != nil {
			break
		}
		out := Outcome{Case: c}
		started := time.Now()
		request := answer.Request{Room: "eval", Asker: cmp.Or(c.As, "eval"), Text: c.Ask}
		// The room's talk, and that the message may not be for the bot,
		// go with the message that is checked: the follow-up, if any.
		room, _ := c.said()
		links, _ := c.linked()
		before, _ := c.linkedBefore()
		if c.Follow == "" {
			request.Around, request.Linked, request.Unsure = room, links, c.Unsure
		} else {
			request.Linked = before
		}
		result, err := a.Answer(ctx, request)
		out.add(result)
		if err == nil && c.Follow != "" {
			request.Prior = []answer.Turn{{Text: c.Ask}, {Assistant: true, Text: result.Text}}
			// What the first message linked to and was read stays with
			// the conversation.
			for _, l := range before {
				if l.Unread == "" {
					l.Earlier = true
					links = append(links, l)
				}
			}
			request.Text, request.Around, request.Linked, request.Unsure = c.Follow, room, links, c.Unsure
			result, err = a.Answer(ctx, request)
			out.add(result)
		}
		out.Seconds, out.Answer = time.Since(started).Seconds(), result.Text
		if err != nil {
			out.Problems = []string{"failed: " + err.Error()}
		} else {
			out.Problems = Check(c, result)
		}
		mark := "ok  "
		if len(out.Problems) > 0 {
			mark = "FAIL"
			failed++
		}
		question := c.Ask
		if c.Follow != "" {
			question += " → " + c.Follow
		}
		fmt.Fprintf(w, "%s  %d requests  $%.5f  %4.1f s  %s\n", mark, out.Calls, out.USD, out.Seconds, question)
		for _, p := range out.Problems {
			fmt.Fprintf(w, "      - %s\n", p)
		}
		if len(out.Problems) > 0 && result.Pass {
			fmt.Fprint(w, "      it passed on the message\n")
		}
		if len(out.Problems) > 0 && out.Answer != "" {
			fmt.Fprintf(w, "      the answer:\n        %s\n", strings.ReplaceAll(strings.TrimSpace(out.Answer), "\n", "\n        "))
		}
		usd += out.USD
		outcomes = append(outcomes, out)
	}
	fmt.Fprintf(w, "\n%d of %d right · $%.4f\n", len(outcomes)-failed, len(outcomes), usd)
	return outcomes
}

func (o *Outcome) add(result answer.Result) {
	if result.Report != nil {
		o.Calls += result.Report.Calls
		o.USD += result.Report.USD
	}
}
