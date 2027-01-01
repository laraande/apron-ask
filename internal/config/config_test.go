package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, name, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func env(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func TestLoad(t *testing.T) {
	path := write(t, "config.toml", "room = \"#ask\"\nallow = [\"lars\"]\nstate_dir = \"/tmp/x\"\nmax_question_age = \"10m\"\n", 0o600)
	tokenFile := write(t, "bot.token", "apron_service_abc\n", 0o600)
	c, err := Load(path, env(map[string]string{"APRON_URL": "ws://127.0.0.1:8080/ws", "APRON_TOKEN_FILE": tokenFile}))
	if err != nil {
		t.Fatal(err)
	}
	if c.DebugRoom != "ask-debug" {
		t.Errorf("debug room = %q, want ask-debug by default", c.DebugRoom)
	}
	if c.Room != "ask" || c.Token != "apron_service_abc" || c.MaxQuestionAge != 10*time.Minute || c.StateDir != "/tmp/x" {
		t.Errorf("config = %+v", c)
	}
	if c.FollowUp != 15*time.Minute {
		t.Errorf("follow_up = %v, want 15m by default", c.FollowUp)
	}
	// "0" is never, which the bot takes as less than nothing.
	off, err := Load(write(t, "off.toml", "room = \"ask\"\nallow = [\"lars\"]\nfollow_up = \"0\"\n", 0o600),
		env(map[string]string{"APRON_URL": "ws://127.0.0.1:8080/ws", "APRON_TOKEN_FILE": tokenFile}))
	if err != nil || off.FollowUp >= 0 {
		t.Errorf("follow_up = \"0\" gave %v, %v; want less than 0 and no error", off.FollowUp, err)
	}
}

func TestLoadRefuses(t *testing.T) {
	good := "room = \"ask\"\nallow = [\"lars\"]\n"
	full := map[string]string{"APRON_URL": "ws://x/ws", "APRON_TOKEN": "t"}
	open := write(t, "open.token", "secret-token-value", 0o644)
	for name, c := range map[string]struct {
		file string
		env  map[string]string
		want string
	}{
		"no room":           {"allow = [\"lars\"]\n", full, "room is not set"},
		"nobody allowed":    {"room = \"ask\"\n", full, "allow lists nobody"},
		"a system identity": {"room = \"ask\"\nallow = [\"~server\"]\n", full, "not a person"},
		"an unknown key":    {good + "rooom = 1\n", full, "does not know"},
		"a bad duration":    {good + "max_question_age = \"soon\"\n", full, "not a duration"},
		"a bad follow_up":   {good + "follow_up = \"-1m\"\n", full, "follow_up"},
		"a readable token":  {good, map[string]string{"APRON_URL": "ws://x/ws", "APRON_TOKEN_FILE": open}, "readable by others"},
		"an unpriced model": {good + "model = \"claude-sonnet-5-6\"\n", full, "[price]"},
		"debug in the room": {good + "debug_room = \"#Ask\"\n", full, "debug_room"},
		"a cap of nothing":  {good + "max_question_usd = 0\n", full, "max_question_usd"},
		"a relative source": {good + "[[source]]\nname = \"x\"\npath = \"docs\"\n", full, "absolute path"},
		"the root":          {good + "[[source]]\nname = \"x\"\npath = \"/\"\n", full, "home directory"},
		"the home folder":   {good + "[[source]]\nname = \"x\"\npath = \"~/\"\n", full, "home directory"},
	} {
		_, err := Load(write(t, "config.toml", c.file, 0o600), env(c.env))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error = %v, want one with %q", name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "secret-token-value") {
			t.Errorf("%s: the error holds the token", name)
		}
	}
}

func TestLoadSourcesAndCaps(t *testing.T) {
	project := t.TempDir()
	repo := t.TempDir()
	state := t.TempDir()
	body := "room = \"ask\"\nallow = [\"lars\"]\nstate_dir = \"" + state + "\"\nmax_day_usd = 2.5\nlink_hosts = [\"apron.chat\"]\n" +
		"[[source]]\nname = \"docs\"\npath = \"" + project + "\"\npatterns = [\"*.md\"]\npin = [\"KEYS.md\"]\n" +
		"[[source]]\nname = \"top\"\npath = \"" + repo + "\"\npatterns = [\"HISTORY.md\"]\ntop_only = true\n"
	c, err := Load(write(t, "config.toml", body, 0o600), env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.Answer.Model != DefaultModel || c.Answer.Effort != "low" || c.Answer.MaxQuestionUSD != 0.05 || c.MaxDayUSD != 2.5 || c.Answer.Price.LongAbove != 100_000 {
		t.Errorf("answer config = %+v, day %v", c.Answer, c.MaxDayUSD)
	}
	if !c.Answer.Links {
		t.Error("references are not linked in a configuration that says nothing of it")
	}
	if off, err := Load(write(t, "off.toml", "links = false\n"+body, 0o600), env(nil)); err != nil || off.Answer.Links {
		t.Errorf("links = false: Links = %v, error %v", off.Answer.Links, err)
	}
	if len(c.Sources) != 2 || c.Sources[0].Name != "docs" || c.Sources[0].Pin[0] != "KEYS.md" || c.Sources[0].TopOnly {
		t.Errorf("sources = %+v", c.Sources)
	}
	if top := c.Sources[1]; top.Name != "top" || !top.TopOnly {
		t.Errorf("the top_only source = %+v", top)
	}
	if err := c.Connection(); err == nil || !strings.Contains(err.Error(), "APRON_URL") {
		t.Errorf("Connection() = %v, want the missing address", err)
	}
	// A source may not hold the bot's own state or configuration.
	for name, bad := range map[string]string{"the state": filepath.Dir(state), "the configuration": ""} {
		dir := t.TempDir()
		if bad == "" {
			bad = dir
		}
		path := filepath.Join(dir, "config.toml")
		text := "room = \"ask\"\nallow = [\"lars\"]\nstate_dir = \"" + state + "\"\n[[source]]\nname = \"x\"\npath = \"" + bad + "\"\n"
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path, env(nil)); err == nil || !strings.Contains(err.Error(), "holds") {
			t.Errorf("a source that holds %s: %v", name, err)
		}
	}
}

func TestRoomAndAllowFromTheEnvironment(t *testing.T) {
	// A container's file names neither: where it runs does.
	path := write(t, "config.toml", "state_dir = \"/tmp/x\"\n", 0o600)
	c, err := Load(path, env(map[string]string{"APRON_ASK_ROOM": "#help", "APRON_ASK_ALLOW": "lars, mira ,"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Room != "help" || len(c.Allow) != 2 || c.Allow[0] != "lars" || c.Allow[1] != "mira" || c.DebugRoom != "help-debug" {
		t.Errorf("config = %+v", c)
	}
	// They take the place of the file's.
	path = write(t, "config.toml", "room = \"ask\"\nallow = [\"lars\"]\nstate_dir = \"/tmp/x\"\n", 0o600)
	if c, err = Load(path, env(map[string]string{"APRON_ASK_ALLOW": "mira"})); err != nil || c.Room != "ask" || len(c.Allow) != 1 || c.Allow[0] != "mira" {
		t.Errorf("config = %+v, %v", c, err)
	}
	// The bot's name is the file's, or the environment's in its place.
	path = write(t, "config.toml", "room = \"ask\"\nallow = [\"lars\"]\nstate_dir = \"/tmp/x\"\nbot_name = \" Docs bot \"\n", 0o600)
	if c, err = Load(path, env(nil)); err != nil || c.BotName != "Docs bot" {
		t.Errorf("bot_name from the file = %q, %v", c.BotName, err)
	}
	if c, err = Load(path, env(map[string]string{"APRON_ASK_BOT_NAME": "Help bot"})); err != nil || c.BotName != "Help bot" {
		t.Errorf("bot_name from the environment = %q, %v", c.BotName, err)
	}
	if _, err = Load(path, env(map[string]string{"APRON_ASK_BOT_NAME": "Help\nbot"})); err == nil {
		t.Error("a name of two lines loaded")
	}
	// The debug room is the file's, or the environment's in its place: a
	// container is told there the room_id of the room made for it.
	path = write(t, "config.toml", "room = \"ask\"\nallow = [\"lars\"]\nstate_dir = \"/tmp/x\"\ndebug_room = \"ops\"\n", 0o600)
	if c, err = Load(path, env(nil)); err != nil || c.DebugRoom != "ops" {
		t.Errorf("debug_room from the file = %q, %v", c.DebugRoom, err)
	}
	if c, err = Load(path, env(map[string]string{"APRON_ASK_DEBUG_ROOM": " #private_123 "})); err != nil || c.DebugRoom != "private_123" {
		t.Errorf("debug_room from the environment = %q, %v", c.DebugRoom, err)
	}
	if _, err = Load(path, env(map[string]string{"APRON_ASK_DEBUG_ROOM": "Ask"})); err == nil {
		t.Error("the ask room loaded as its own debug room")
	}
	// Which messages it answers is the file's, or the environment's in
	// its place: all of them, unless told otherwise.
	if c, err = Load(path, env(nil)); err != nil || c.Addressed {
		t.Errorf("answer by default: addressed = %v, %v", c.Addressed, err)
	}
	if c, err = Load(path, env(map[string]string{"APRON_ASK_ANSWER": " addressed "})); err != nil || !c.Addressed {
		t.Errorf("answer from the environment: addressed = %v, %v", c.Addressed, err)
	}
	path = write(t, "config.toml", "room = \"ask\"\nallow = [\"lars\"]\nstate_dir = \"/tmp/x\"\nanswer = \"addressed\"\n", 0o600)
	if c, err = Load(path, env(nil)); err != nil || !c.Addressed {
		t.Errorf("answer from the file: addressed = %v, %v", c.Addressed, err)
	}
	if c, err = Load(path, env(map[string]string{"APRON_ASK_ANSWER": "all"})); err != nil || c.Addressed {
		t.Errorf("answer from the environment over the file: addressed = %v, %v", c.Addressed, err)
	}
	if _, err = Load(path, env(map[string]string{"APRON_ASK_ANSWER": "mentions"})); err == nil || !strings.Contains(err.Error(), "addressed") {
		t.Errorf("an answer that is neither: %v", err)
	}
	for name, vars := range map[string]map[string]string{
		"nobody to answer": {"APRON_ASK_ROOM": "help"}, "no room": {"APRON_ASK_ALLOW": "lars"}, "a system identity": {"APRON_ASK_ROOM": "help", "APRON_ASK_ALLOW": "~server"},
	} {
		if _, err := Load(write(t, "config.toml", "state_dir = \"/tmp/x\"\n", 0o600), env(vars)); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
}
