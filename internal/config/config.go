// Package config reads apron-ask's configuration: a TOML file for what may
// be written down, and the environment for the server's address and the
// bot's token, which are never in a file of the repo.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/BurntSushi/toml"

	"github.com/laraande/apron-ask/internal/answer"
	"github.com/laraande/apron-ask/internal/sources"
)

// DefaultModel is the model the bot answers with.
const DefaultModel = "claude-haiku-5-5"

// Config is what the bot runs with.
type Config struct {
	// Room is the room questions are asked in: its room_id or its title.
	Room string
	// Allow are the user_ids the bot answers.
	Allow []string
	// StateDir is where the bot keeps its place and its open threads.
	StateDir string
	// MaxQuestionAge is how old a question may be when the bot catches up
	// on it.
	MaxQuestionAge time.Duration
	// SessionIdle is how long a thread may be idle before its session
	// ends; 0 is never.
	SessionIdle time.Duration
	// FollowUp is how long after an answer in the room a message of its
	// asker's that replies to nothing still continues the conversation;
	// less than 0 is never.
	FollowUp time.Duration
	// Addressed is set where the bot answers in the room only what is
	// meant for it, and not every message of the people it answers: a
	// room where they also talk to each other.
	Addressed bool

	// DebugRoom is the room the bot posts what each answer took to, by
	// id or title; empty is none.
	DebugRoom string
	// BotName is the name the bot gives its account as it starts; empty
	// leaves the account's name as it is.
	BotName string

	// TraceDays is how many days the trace of each answer is kept; 0
	// keeps none.
	TraceDays int

	// Sources are the folders the bot may read. With none, it has no
	// model, and its answers are canned.
	Sources []sources.Folder
	// Answer is how the model answers, and MaxDayUSD the most it spends
	// in a day.
	Answer    answer.Config
	MaxDayUSD float64

	// URL is the server's WebSocket address, and Token the bot account's
	// token. Both come from the environment, and neither is ever logged.
	URL   string
	Token string
}

// file is the TOML file.
type file struct {
	Room           string   `toml:"room"`
	Allow          []string `toml:"allow"`
	StateDir       string   `toml:"state_dir"`
	MaxQuestionAge string   `toml:"max_question_age"`
	SessionIdle    *string  `toml:"session_idle"`
	FollowUp       *string  `toml:"follow_up"`
	Answer         string   `toml:"answer"`
	DebugRoom      *string  `toml:"debug_room"`
	BotName        string   `toml:"bot_name"`
	TraceDays      *int     `toml:"trace_days"`

	Model              string   `toml:"model"`
	Effort             string   `toml:"effort"`
	MaxQuestionUSD     *float64 `toml:"max_question_usd"`
	MaxDayUSD          *float64 `toml:"max_day_usd"`
	MaxCalls           int      `toml:"max_calls"`
	QuestionsPerMinute int      `toml:"questions_per_minute"`
	LinkHosts          []string `toml:"link_hosts"`
	Links              *bool    `toml:"links"`
	Price              *struct {
		Input      float64 `toml:"input"`
		Output     float64 `toml:"output"`
		CacheWrite float64 `toml:"cache_write"`
		CacheRead  float64 `toml:"cache_read"`
		LongAbove  int64   `toml:"long_above"`
		LongFactor float64 `toml:"long_factor"`
	} `toml:"price"`
	Sources []struct {
		Name     string   `toml:"name"`
		Path     string   `toml:"path"`
		Patterns []string `toml:"patterns"`
		Tests    []string `toml:"tests"`
		Pin      []string `toml:"pin"`
		TopOnly  bool     `toml:"top_only"`
	} `toml:"source"`
}

// DefaultPath is where the configuration file is looked for.
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "config.toml"
	}
	return filepath.Join(home, ".config", "apron-ask", "config.toml")
}

// Load reads the file at path, and the environment through getenv. It
// does not ask for the server's address and token: Connection does.
func Load(path string, getenv func(string) string) (Config, error) {
	var f file
	meta, err := toml.DecodeFile(path, &f)
	if err != nil {
		return Config{}, fmt.Errorf("config: reading %s: %w", path, err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return Config{}, fmt.Errorf("config: %s has a setting this version does not know: %s", path, unknown[0])
	}
	home, _ := os.UserHomeDir()
	c := Config{
		Room:           strings.TrimPrefix(strings.TrimSpace(f.Room), "#"),
		Allow:          f.Allow,
		StateDir:       expand(f.StateDir, home),
		MaxQuestionAge: time.Hour,
		MaxDayUSD:      1,
		Answer: answer.Config{
			Model: DefaultModel, Effort: "low", Price: answer.Haiku55,
			MaxQuestionUSD: 0.05, MaxCalls: f.MaxCalls, PerMinute: f.QuestionsPerMinute, LinkHosts: f.LinkHosts,
			// A reference is linked to its lines on GitHub unless the
			// file says not to.
			Links: f.Links == nil || *f.Links,
		},
		URL:   getenv("APRON_URL"),
		Token: strings.TrimSpace(getenv("APRON_TOKEN")),
	}
	// A container has one configuration for every place it runs, and is
	// told there which room it is in and whom it answers.
	if room := strings.TrimSpace(getenv("APRON_ASK_ROOM")); room != "" {
		c.Room = strings.TrimPrefix(room, "#")
	}
	if allow := strings.TrimSpace(getenv("APRON_ASK_ALLOW")); allow != "" {
		c.Allow = nil
		for id := range strings.SplitSeq(allow, ",") {
			if id = strings.TrimSpace(id); id != "" {
				c.Allow = append(c.Allow, id)
			}
		}
	}
	// Its name too: the account is the server's, and so is what suits it.
	c.BotName = strings.TrimSpace(f.BotName)
	if name := strings.TrimSpace(getenv("APRON_ASK_BOT_NAME")); name != "" {
		c.BotName = name
	}
	if strings.ContainsFunc(c.BotName, unicode.IsControl) {
		return Config{}, errors.New("config: bot_name has a control character, such as a line break")
	}
	if c.SessionIdle = 24 * time.Hour; f.SessionIdle != nil {
		if c.SessionIdle, err = time.ParseDuration(*f.SessionIdle); err != nil || c.SessionIdle < 0 {
			return Config{}, fmt.Errorf("config: session_idle %q is not a duration such as 24h, or 0 for never", *f.SessionIdle)
		}
	}
	if c.FollowUp = 15 * time.Minute; f.FollowUp != nil {
		if c.FollowUp, err = time.ParseDuration(*f.FollowUp); err != nil || c.FollowUp < 0 {
			return Config{}, fmt.Errorf("config: follow_up %q is not a duration such as 15m, or 0 for never", *f.FollowUp)
		}
		if c.FollowUp == 0 {
			c.FollowUp = -1
		}
	}
	// Which messages in the room it answers is a matter of the room too:
	// whether people talk to each other there.
	which := strings.TrimSpace(f.Answer)
	if given := strings.TrimSpace(getenv("APRON_ASK_ANSWER")); given != "" {
		which = given
	}
	switch which {
	case "", "all":
	case "addressed":
		c.Addressed = true
	default:
		return Config{}, fmt.Errorf("config: answer is %q: it is \"all\", for every message in the room of the people in allow, or \"addressed\", for those meant for the bot", which)
	}
	if f.MaxQuestionAge != "" {
		if c.MaxQuestionAge, err = time.ParseDuration(f.MaxQuestionAge); err != nil || c.MaxQuestionAge <= 0 {
			return Config{}, fmt.Errorf("config: max_question_age %q is not a duration such as 1h", f.MaxQuestionAge)
		}
	}
	if c.DebugRoom = c.Room + "-debug"; f.DebugRoom != nil {
		c.DebugRoom = strings.TrimPrefix(strings.TrimSpace(*f.DebugRoom), "#")
	}
	// A container is told its debug room where it runs, as it is its ask
	// room: beside a private ask room that is the room_id of a room made
	// for it, which no file in the image could name.
	if room := strings.TrimSpace(getenv("APRON_ASK_DEBUG_ROOM")); room != "" {
		c.DebugRoom = strings.TrimPrefix(room, "#")
	}
	if c.DebugRoom != "" && strings.EqualFold(c.DebugRoom, c.Room) {
		return Config{}, errors.New("config: debug_room is the room questions are asked in; name another, or \"\" for none")
	}
	if c.TraceDays = 14; f.TraceDays != nil {
		c.TraceDays = *f.TraceDays
	}
	if c.TraceDays < 0 {
		return Config{}, errors.New("config: trace_days is a number of days, or 0 to keep no traces")
	}
	if c.StateDir == "" {
		if home == "" {
			return Config{}, errors.New("config: state_dir is not set, and there is no home directory to default to")
		}
		c.StateDir = filepath.Join(home, ".local", "state", "apron-ask")
	}
	if c.Token == "" {
		if tokenFile := getenv("APRON_TOKEN_FILE"); tokenFile != "" {
			if c.Token, err = readToken(tokenFile); err != nil {
				return Config{}, err
			}
		}
	}
	switch {
	case c.Room == "":
		return Config{}, errors.New("config: room is not set")
	case len(c.Allow) == 0:
		return Config{}, errors.New("config: allow lists nobody, so the bot would answer no one")
	}
	for _, id := range c.Allow {
		if strings.TrimSpace(id) == "" || strings.HasPrefix(id, "~") {
			return Config{}, fmt.Errorf("config: allow has %q, which is not a person's user_id", id)
		}
	}

	if f.Model != "" {
		c.Answer.Model = f.Model
	}
	if f.Effort != "" {
		c.Answer.Effort = f.Effort
	}
	if f.MaxQuestionUSD != nil {
		c.Answer.MaxQuestionUSD = *f.MaxQuestionUSD
	}
	if f.MaxDayUSD != nil {
		c.MaxDayUSD = *f.MaxDayUSD
	}
	switch {
	case f.Price != nil:
		c.Answer.Price = answer.Price{
			Input: f.Price.Input, Output: f.Price.Output, CacheWrite: f.Price.CacheWrite, CacheRead: f.Price.CacheRead,
			LongAbove: f.Price.LongAbove, LongFactor: f.Price.LongFactor,
		}
		if c.Answer.Price.Input <= 0 || c.Answer.Price.Output <= 0 {
			return Config{}, errors.New("config: [price] needs input and output, in US dollars per million tokens")
		}
	case c.Answer.Model != DefaultModel:
		return Config{}, fmt.Errorf("config: the model is %s, whose prices this version does not know: set them in [price], so that the caps count right", c.Answer.Model)
	}
	if c.Answer.MaxQuestionUSD <= 0 || c.MaxDayUSD < c.Answer.MaxQuestionUSD {
		return Config{}, errors.New("config: max_question_usd must be more than 0, and max_day_usd at least as much")
	}

	for _, src := range f.Sources {
		folder := sources.Folder{Name: src.Name, Path: expand(src.Path, home), Patterns: src.Patterns, Tests: src.Tests, Pin: src.Pin, TopOnly: src.TopOnly}
		if err := checkFolder(folder, home, c.StateDir, path); err != nil {
			return Config{}, err
		}
		c.Sources = append(c.Sources, folder)
	}
	return c, nil
}

// Connection reports what is missing to connect to the server.
func (c Config) Connection() error {
	switch {
	case c.URL == "":
		return errors.New("config: APRON_URL is not set")
	case c.Token == "":
		return errors.New("config: neither APRON_TOKEN nor APRON_TOKEN_FILE is set")
	}
	return nil
}

// expand makes a path that starts with ~/ one in the home directory.
func expand(path, home string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok && home != "" {
		return filepath.Join(home, rest)
	}
	return path
}

// checkFolder refuses a folder to read that would let the bot read more
// than a project: one that holds the home directory (as / and the home
// directory itself do), the bot's state, or its configuration.
func checkFolder(f sources.Folder, home, stateDir, configPath string) error {
	if !filepath.IsAbs(f.Path) {
		return fmt.Errorf("config: the source %s needs an absolute path, or one that starts with ~/", f.Name)
	}
	resolved, err := filepath.EvalSymlinks(f.Path)
	if err != nil {
		return fmt.Errorf("config: the source %s: its folder cannot be opened", f.Name)
	}
	for _, held := range [][2]string{{"your home directory", home}, {"the bot's state folder", stateDir}, {"the bot's configuration", configPath}} {
		what, other := held[0], held[1]
		if other == "" {
			continue
		}
		if real, err := filepath.EvalSymlinks(other); err == nil {
			other = real
		}
		if rel, err := filepath.Rel(resolved, other); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("config: the source %s holds %s: name a project's folder instead", f.Name, what)
		}
	}
	return nil
}

// readToken reads the token in the file at path, which only its owner may
// read. The error never holds the file's content.
func readToken(path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("config: the token file %s cannot be read", path)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("config: the token file %s is readable by others; chmod 600 it", path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("config: the token file %s cannot be read", path)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return "", fmt.Errorf("config: the token file %s is empty", path)
	}
	return token, nil
}
