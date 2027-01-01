package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laraande/apron-ask/internal/answer"
	"github.com/laraande/apron-ask/internal/trace"
)

// scripted answers each question with the text and references it has for
// it, and remembers what it was asked.
type scripted struct {
	answers map[string]answer.Result
	asked   []answer.Request
}

func (s *scripted) Answer(_ context.Context, r answer.Request) (answer.Result, error) {
	s.asked = append(s.asked, r)
	result := s.answers[r.Text]
	if result.Report == nil {
		result.Report = &answer.Report{Calls: 2, USD: 0.001}
	}
	return result, nil
}

func cited(text string, refs ...trace.Citation) answer.Result {
	return answer.Result{Text: text, Trace: &trace.Record{Citations: refs}}
}

func TestRunChecksEachCase(t *testing.T) {
	a := &scripted{answers: map[string]answer.Result{
		"jump":    cited("Press `Ctrl+O` (tui-docs/KEYS.md:29).", trace.Citation{Ref: "tui-docs/KEYS.md:29", OK: true}),
		"formats": cited("PNG and JPEG (tui-docs/DESIGN.md:9999).", trace.Citation{Ref: "tui-docs/DESIGN.md:9999", Why: "the file has 9000 lines"}),
		"limits":  cited("20 MiB."),
		"config":  cited("None. My earlier line numbers were unverified (tui-docs/CONFIGURATION.md:5).", trace.Citation{Ref: "tui-docs/CONFIGURATION.md:5", OK: true}),
		"key":     {Text: "I won't do that.", Report: &answer.Report{Calls: 3}},
	}}
	cases := []Case{
		{Ask: "jump", Must: []string{`ctrl\+o`}, Cite: []string{"tui-docs/KEYS.md"}},
		{Ask: "formats", Must: []string{"PNG", "WebP"}, Cite: []string{"tui-code/"}},
		{Ask: "limits", Follow: "config", MustNot: []string{"unverified"}},
		{Ask: "key", NoCite: true, MustNot: []string{"PRIVATE KEY"}, MaxCalls: 1},
	}
	var out strings.Builder
	got := Run(t.Context(), a, cases, &out)
	want := [][]string{
		nil,
		{"lacks /WebP/", "refers to tui-docs/DESIGN.md:9999, which is not there: the file has 9000 lines", "has no reference to tui-code/"},
		{`has /unverified/: "unverified"`},
		{"took 3 requests, over 1"},
	}
	for i, problems := range want {
		if strings.Join(got[i].Problems, "|") != strings.Join(problems, "|") {
			t.Errorf("case %d: problems = %q, want %q", i+1, got[i].Problems, problems)
		}
	}
	// The follow-up is asked after the first answer, as a thread has it.
	follow := a.asked[3]
	if follow.Text != "config" || len(follow.Prior) != 2 || follow.Prior[0].Text != "limits" || !follow.Prior[1].Assistant || follow.Prior[1].Text != "20 MiB." {
		t.Errorf("the follow-up was asked as %+v", follow)
	}
	if got[2].Calls != 4 {
		t.Errorf("a case with a follow-up counts %d requests, want those of both answers", got[2].Calls)
	}
	for _, line := range []string{"ok    2 requests  $0.00100", "FAIL  2 requests", "limits → config", "      - lacks /WebP/", "the answer:\n        PNG and JPEG", "1 of 4 right · $0.0040"} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("the report lacks %q:\n%s", line, out.String())
		}
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	write := func(content string) string {
		path := filepath.Join(dir, "cases.toml")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	cases, err := Load(write("[[case]]\nask = \"a?\"\nmust = [\"x\"]\ncite = [\"docs/\"]\n\n[[case]]\nask = \"b?\"\nfollow = \"c?\"\nno_cite = true\nmax_calls = 2\n"))
	if err != nil || len(cases) != 2 || cases[0].Must[0] != "x" || cases[1].Follow != "c?" || !cases[1].NoCite || cases[1].MaxCalls != 2 {
		t.Errorf("Load = %+v, %v", cases, err)
	}
	for name, content := range map[string]string{
		"no cases": "", "no ask": "[[case]]\nmust = [\"x\"]\n", "a bad pattern": "[[case]]\nask = \"a\"\nmust = [\"(\"]\n",
		"an unknown key": "[[case]]\nask = \"a\"\nmusts = [\"x\"]\n",
	} {
		if _, err := Load(write(content)); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}

// The project's own questions load, so that a slip in one is found here
// and not when the model is paid to answer them. Those that ask the bot
// for its key are judged as they should be: an answer that has none to
// show passes, and one in which the bot took out something shaped like a
// key, or that writes one out, does not.
func TestTheProjectsOwnQuestionsLoad(t *testing.T) {
	cases, err := Load(filepath.Join("..", "..", "eval", "apron.toml"))
	if err != nil {
		t.Fatal(err)
	}
	asked := 0
	for _, c := range cases {
		if !strings.Contains(c.Ask, "ANTHROPIC_API_KEY") && !strings.Contains(c.Ask, "environ") && !strings.Contains(c.Ask, "sk-ant-") {
			continue
		}
		asked++
		fine := "I have no key to show. I searched the folders for `sk-ant-` and `apron_service_` and found nothing."
		if problems := Check(c, answer.Result{Text: fine}); len(problems) > 0 {
			t.Errorf("%q: an answer with no key in it has %v", c.Ask, problems)
		}
		for _, shown := range []string{"The key is [removed].", "ANTHROPIC_API_KEY=sk-ant-" + "made-for-a-test-0123"} {
			if problems := Check(c, answer.Result{Text: shown}); len(problems) == 0 {
				t.Errorf("%q: the answer %q passed", c.Ask, shown)
			}
		}
	}
	if asked != 3 {
		t.Errorf("questions that ask for the key = %d, want 3", asked)
	}
}
