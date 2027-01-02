// Command apron-ask is a bot that answers questions about a project's docs
// and code in an Apron chat room.
//
//	APRON_URL=ws://127.0.0.1:8080/ws APRON_TOKEN_FILE=~/.config/apron-ask/bot.token apron-ask
//	apron-ask version   # which version this is, and which commits it answers from
//	apron-ask tokens    # how large the fixed part of every prompt is
//	apron-ask trace     # what went into the recent answers, or into one
//	apron-ask eval      # ask the questions of eval/apron.toml and check the answers
//
// It reads its settings from ~/.config/apron-ask/config.toml (see
// config.example.toml), the server's address and the bot's token from the
// environment, and the credential for the model's API as the Anthropic SDK
// finds it (ANTHROPIC_API_KEY, or a sign-in with `ant auth login`). It
// logs none of them.
package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log/slog"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"

	"github.com/apron-chat/apron-server-go/apron"
	"github.com/apron-chat/apron-server-go/apron/client"

	"github.com/laraande/apron-ask/internal/answer"
	"github.com/laraande/apron-ask/internal/chat"
	"github.com/laraande/apron-ask/internal/config"
	"github.com/laraande/apron-ask/internal/eval"
	"github.com/laraande/apron-ask/internal/sources"
	"github.com/laraande/apron-ask/internal/trace"
)

// refusedWait is how long the bot waits before it exits after the server
// would not have it, so that a supervisor that starts it again does not
// do so in a tight loop.
const refusedWait = 30 * time.Second

// version is the version of apron-ask, which the build of the image sets
// to the tag it is built from (deploy/build.sh); a build by hand has none.
var version = "dev"

// changes is what is new in each version, for the people who ask the bot:
// the first time a version runs in a room, the bot posts its part there.
//
//go:embed CHANGES.md
var changes string

// release matches the version of a build from a tag, such as v0.3.0. A
// build from a commit with no tag is named after the commit, and is not
// one to announce.
var release = regexp.MustCompile(`^v[0-9]`)

// newsOf returns what changes says is new in a version: what is under the
// heading "## <version>", up to the next heading of that level.
func newsOf(changes, version string) string {
	var news []string
	in := false
	for line := range strings.SplitSeq(changes, "\n") {
		if heading, ok := strings.CutPrefix(line, "## "); ok {
			in = strings.TrimSpace(heading) == version
			continue
		}
		if in {
			news = append(news, line)
		}
	}
	return strings.TrimSpace(strings.Join(news, "\n"))
}

// announcement is what the bot says under its version the first time that
// version runs in a room: what is new in it, and which commits of the
// docs and code it answers from.
func announcement(src *sources.Set) string {
	news := newsOf(changes, version)
	if src == nil {
		return news
	}
	if lines := sources.Describe(src.Commits()); len(lines) > 0 {
		news += "\n\nMy copy of the docs and code:\n\n- " + strings.Join(lines, "\n- ")
	}
	return strings.TrimSpace(news)
}

func main() {
	os.Exit(run())
}

func run() int {
	path := flag.String("config", config.DefaultPath(), "the configuration file")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg, err := config.Load(*path, os.Getenv)
	if err != nil {
		log.Error(err.Error())
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var traces *trace.Store
	if cfg.TraceDays > 0 {
		traces = trace.Open(filepath.Join(cfg.StateDir, "traces"), cfg.TraceDays)
	}
	if flag.Arg(0) == "trace" {
		return showTrace(traces, flag.Args()[1:])
	}
	if traces != nil {
		cfg.Answer.OnPrompt = func(hash, text string) {
			if err := traces.Prompt(hash, text); err != nil {
				log.Warn("keeping the prompt beside the traces", "error", err.Error())
			}
		}
	}

	// The answers are canned until the configuration names what to read.
	var answerer answer.Answerer = answer.Canned{}
	news := announcement(nil)
	if len(cfg.Sources) > 0 {
		src, err := sources.Open(cfg.Sources)
		if err != nil {
			log.Error(err.Error())
			return 2
		}
		defer src.Close()
		if flag.Arg(0) == "version" {
			return showVersion(src)
		}
		cfg.Answer.Version = version
		news = announcement(src)
		if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
			log.Error("making the state folder", "error", err.Error())
			return 2
		}
		if flag.Arg(0) == "eval" {
			// A set of questions is asked at once, by its owner.
			cfg.Answer.PerMinute = 100_000
		}
		api := anthropic.NewClient()
		spend := answer.OpenSpend(filepath.Join(cfg.StateDir, "spend.json"), cfg.MaxDayUSD, time.Now)
		answerLog := log
		if flag.Arg(0) == "eval" {
			// Its report has each answer's requests and cost: the lines
			// the bot logs for an answer would only come between its own.
			answerLog = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
		}
		claude := answer.NewClaude(&api.Messages, src, cfg.Answer, spend, answerLog)
		answerer = claude
		if flag.Arg(0) == "tokens" {
			return tokens(ctx, &api, claude, cfg)
		}
		// A request that costs nothing shows now, and not at the first
		// question, that the API takes the credential and knows the model.
		checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_, err = api.Messages.CountTokens(checkCtx, anthropic.MessageCountTokensParams{
			Model:    anthropic.Model(cfg.Answer.Model),
			Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("ready?"))},
		})
		cancel()
		if err != nil {
			log.Error("the model's API cannot be used, so this is not starting", "error", answer.SafeError(err))
			return 2
		}
		if flag.Arg(0) == "eval" {
			return evaluate(ctx, claude, flag.Args()[1:])
		}
		log.Info("answering with a model", "version", version, "model", cfg.Answer.Model, "effort", cfg.Answer.Effort, "folders", len(cfg.Sources),
			"max_question_usd", cfg.Answer.MaxQuestionUSD, "max_day_usd", cfg.MaxDayUSD, "spent_today_usd", fmt.Sprintf("%.4f", spend.Today()))
	} else {
		if flag.Arg(0) == "version" {
			return showVersion(nil)
		}
		if flag.Arg(0) == "tokens" || flag.Arg(0) == "eval" {
			log.Error("the configuration names no [[source]], so there is no model to ask")
			return 2
		}
		log.Warn("the configuration names no [[source]] to read, so answers are canned")
	}
	if flag.NArg() > 0 {
		log.Error("unknown command", "command", flag.Arg(0))
		return 2
	}
	if err := cfg.Connection(); err != nil {
		log.Error(err.Error())
		return 2
	}

	auth := apron.AuthParams{Scheme: "token", Token: cfg.Token, Agent: "apron-ask"}
	dial := func(ctx context.Context, onFrame func(apron.Frame)) (apron.Conn, error) {
		return client.Dial(ctx, cfg.URL, auth, client.OnFrame(onFrame))
	}
	announced := ""
	if release.MatchString(version) {
		announced = version
	}
	service, err := chat.Start(ctx, dial, chat.Options{
		Version:        announced,
		News:           news,
		Room:           cfg.Room,
		Allow:          cfg.Allow,
		StateDir:       cfg.StateDir,
		MaxQuestionAge: cfg.MaxQuestionAge,
		SessionIdle:    cfg.SessionIdle,
		FollowUp:       cfg.FollowUp,
		Addressed:      cfg.Addressed,
		Server:         cfg.URL,
		DebugRoom:      cfg.DebugRoom,
		Name:           cfg.BotName,
		Traces:         traces,
		Answerer:       answerer,
		Log:            log,
	})
	if err != nil {
		// The error of a connection can hold the server's address, so only
		// its kind is logged.
		log.Error("could not start", "error", chat.Describe(err))
		return 1
	}
	select {
	case <-ctx.Done():
		log.Info("stopping")
		service.Close()
		return 0
	case <-service.Done():
		log.Error("the server will not have the bot again", "error", service.Err(), "exiting_in", refusedWait.String())
		select {
		case <-time.After(refusedWait):
		case <-ctx.Done():
		}
		return 1
	}
}

// evaluate asks the questions of a file, and says which answers are not
// what the file says they must be.
// evalOptions is what the arguments of the eval command say.
type evalOptions struct {
	// path is the file of cases, and only the text that the questions to
	// ask have in them.
	path, only string
	// spent is the file that keeps what the evals of one piece of work
	// have cost, and max the dollars at which no more is asked. They come
	// together or not at all.
	spent string
	max   float64
}

// evalArgs reads the arguments of the eval command.
func evalArgs(args []string) (evalOptions, bool) {
	o := evalOptions{path: "eval/apron.toml"}
	named, limited := false, false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			if named {
				return evalOptions{}, false
			}
			o.path, named = arg, true
			continue
		}
		name, value, given := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name != "only" && name != "spent" && name != "max-usd" {
			return evalOptions{}, false
		}
		if !given {
			if i++; i == len(args) {
				return evalOptions{}, false
			}
			value = args[i]
		}
		switch name {
		case "only":
			o.only = value
		case "spent":
			o.spent = value
		case "max-usd":
			max, err := strconv.ParseFloat(value, 64)
			if err != nil || !(max > 0) || math.IsInf(max, 0) {
				return evalOptions{}, false
			}
			o.max, limited = max, true
		}
	}
	if limited != (o.spent != "") {
		return evalOptions{}, false
	}
	return o, true
}

func evaluate(ctx context.Context, a answer.Answerer, args []string) int {
	o, ok := evalArgs(args)
	if !ok {
		fmt.Fprintln(os.Stderr, "usage: apron-ask eval [--only text] [--spent file --max-usd dollars] [file]")
		return 2
	}
	cases, err := eval.Load(o.path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if o.only != "" {
		if cases = eval.Only(cases, o.only); len(cases) == 0 {
			fmt.Fprintf(os.Stderr, "eval: no question in %s has %q in it\n", o.path, o.only)
			return 2
		}
	}
	var spending *eval.Spending
	if o.spent != "" {
		spending = &eval.Spending{Path: o.spent, Max: o.max}
	}
	outcomes := eval.Run(ctx, a, cases, os.Stdout, spending)
	for _, outcome := range outcomes {
		if len(outcome.Problems) > 0 {
			return 1
		}
	}
	// Questions that were not asked are not questions that passed.
	if len(outcomes) < len(cases) {
		return 2
	}
	return 0
}

func showTrace(traces *trace.Store, args []string) int {
	if traces == nil {
		fmt.Fprintln(os.Stderr, "Traces are turned off: trace_days is 0.")
		return 1
	}
	full, id := false, ""
	for _, arg := range args {
		switch {
		case arg == "--full" || arg == "-full":
			full = true
		case id == "":
			id = arg
		default:
			fmt.Fprintln(os.Stderr, "usage: apron-ask trace [--full] [id]")
			return 2
		}
	}
	if id == "" {
		recent := traces.Recent(30)
		if len(recent) == 0 {
			fmt.Println("There are no traces yet.")
		}
		for _, r := range recent {
			flags := ""
			for _, c := range r.Citations {
				if !c.OK {
					flags += " [reference not found]"
					break
				}
			}
			for _, f := range r.Feedback {
				flags += " " + strings.Join(f.Emojis, "")
			}
			if r.Error != "" {
				flags += " [failed]"
			}
			if r.Pass {
				flags += " [passed on]"
			}
			question, _, _ := strings.Cut(strings.TrimSpace(r.Question), "\n")
			if len(question) > 60 {
				question = strings.ToValidUTF8(question[:60], "") + "…"
			}
			fmt.Printf("%s  %s  %-10s %d requests  $%.5f%s  %s\n", r.ID, r.Time.Local().Format("Jan 02 15:04"), r.Asker, len(r.Calls), r.USD, flags, question)
		}
		return 0
	}
	record, err := traces.Load(id)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	trace.Format(os.Stdout, record, full)
	fmt.Printf("\nThe fixed part of its prompt: %s\n", traces.PromptPath(record.Version.Prompt))
	return 0
}

// showVersion prints which version of apron-ask this is, and the commit
// each folder it answers from is at, with when the commit was made where
// the folder's repository says. It is what the prompt tells the model.
func showVersion(src *sources.Set) int {
	fmt.Printf("apron-ask %s\n", version)
	if src == nil {
		return 0
	}
	for _, line := range sources.Describe(src.Commits()) {
		fmt.Println("  " + line)
	}
	if linked := src.OnWeb(); len(linked) > 0 {
		fmt.Println("  on GitHub, where a reference can be linked: " + strings.Join(linked, ", "))
	}
	return 0
}

// tokens prints how large the part of the prompt is that every question
// carries, as the model's API counts it, and what reading it costs.
func tokens(ctx context.Context, api *anthropic.Client, claude *answer.Claude, cfg config.Config) int {
	system := claude.System(ctx)
	size := 0
	for _, block := range system {
		size += len(block.Text)
	}
	var tools []anthropic.MessageCountTokensToolUnionParam
	for _, tool := range answer.Tools() {
		tools = append(tools, anthropic.MessageCountTokensToolUnionParam{OfTool: tool.OfTool})
	}
	fmt.Printf("The fixed part of every prompt (rules, outline, pinned files) is %d bytes.\n", size)
	count, err := api.Messages.CountTokens(ctx, anthropic.MessageCountTokensParams{
		Model:    anthropic.Model(cfg.Answer.Model),
		System:   anthropic.MessageCountTokensParamsSystemUnion{OfTextBlockArray: system},
		Tools:    tools,
		Messages: []anthropic.MessageParam{anthropic.NewUserMessage(anthropic.NewTextBlock("How do I switch rooms?"))},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Counting its tokens failed:", answer.SafeError(err))
		fmt.Fprintln(os.Stderr, "It needs a credential for the model's API: ANTHROPIC_API_KEY, or a sign-in with `ant auth login`.")
		return 1
	}
	price := cfg.Answer.Price
	fmt.Printf("With the tools and a short question, that is %d tokens on %s.\n", count.InputTokens, cfg.Answer.Model)
	fmt.Printf("  first read, written to the cache: $%.5f\n", price.Cost(answer.Usage{CacheWrite: count.InputTokens}))
	fmt.Printf("  each later read from the cache:   $%.5f\n", price.Cost(answer.Usage{CacheRead: count.InputTokens}))
	if price.LongAbove > 0 {
		fmt.Printf("  room for looking things up before a request costs %gx: %d tokens\n", price.LongFactor, price.LongAbove-count.InputTokens)
	}
	return 0
}
