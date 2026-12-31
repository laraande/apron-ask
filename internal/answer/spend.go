package answer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Usage is the tokens of one or more requests to the model.
type Usage struct {
	// Input are the prompt tokens that were neither read from the cache
	// nor written to it.
	Input      int64 `json:"input"`
	CacheWrite int64 `json:"cache_write"`
	CacheRead  int64 `json:"cache_read"`
	Output     int64 `json:"output"`
}

// Prompt is the size of the prompt: every token the model read.
func (u Usage) Prompt() int64 { return u.Input + u.CacheWrite + u.CacheRead }

// Add adds the tokens of another request.
func (u *Usage) Add(o Usage) {
	u.Input += o.Input
	u.CacheWrite += o.CacheWrite
	u.CacheRead += o.CacheRead
	u.Output += o.Output
}

// Price is what a model's tokens cost, in US dollars per million.
type Price struct {
	Input      float64
	Output     float64
	CacheWrite float64
	CacheRead  float64
	// LongAbove is the prompt size above which a whole request costs
	// LongFactor times as much; 0 is no such size.
	LongAbove  int64
	LongFactor float64
}

// Haiku55 is the price of Claude Haiku 5.5: prompts over 100,000 tokens
// cost five times as much.
var Haiku55 = Price{Input: 0.10, Output: 0.50, CacheWrite: 0.125, CacheRead: 0.01, LongAbove: 100_000, LongFactor: 5}

// Cost is what one request with this usage cost, in US dollars.
func (p Price) Cost(u Usage) float64 {
	cost := (float64(u.Input)*p.Input + float64(u.Output)*p.Output +
		float64(u.CacheWrite)*p.CacheWrite + float64(u.CacheRead)*p.CacheRead) / 1e6
	if p.LongAbove > 0 && u.Prompt() > p.LongAbove {
		cost *= p.LongFactor
	}
	return cost
}

// day is what was spent on one day, as the spend file holds it.
type day struct {
	Day       string  `json:"day"`
	USD       float64 `json:"usd"`
	Questions int     `json:"questions"`
	Usage     Usage   `json:"tokens"`
}

// Spend keeps what was spent today, in a file, against a cap for the day.
// Its methods are safe for concurrent use.
type Spend struct {
	path string
	cap  float64
	now  func() time.Time

	mu       sync.Mutex
	today    day
	reserved float64
}

// OpenSpend reads what was spent today from the file at path, nothing
// when there is no file yet or it is of another day.
func OpenSpend(path string, capUSD float64, now func() time.Time) *Spend {
	s := &Spend{path: path, cap: capUSD, now: now}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &s.today)
	}
	return s
}

// rollLocked starts a new day when the date has changed.
func (s *Spend) rollLocked() {
	if today := s.now().Format(time.DateOnly); s.today.Day != today {
		s.today = day{Day: today}
	}
}

// Reserve sets aside up to amount for a question that is about to be
// answered, and reports whether the day's cap has room for it: what is
// spent and what others have set aside count against it, so that
// questions answered at the same time cannot pass the cap together.
func (s *Spend) Reserve(amount float64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollLocked()
	if s.today.USD+s.reserved+amount > s.cap {
		return false
	}
	s.reserved += amount
	return true
}

// Settle records what a question cost in place of what was set aside.
func (s *Spend) Settle(reserved, cost float64, usage Usage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollLocked()
	s.reserved = max(0, s.reserved-reserved)
	s.today.USD += cost
	s.today.Questions++
	s.today.Usage.Add(usage)
	raw, err := json.MarshalIndent(s.today, "", "  ")
	if err != nil {
		return
	}
	tmp := filepath.Join(filepath.Dir(s.path), ".spend.tmp")
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, s.path)
	}
}

// Today is what was spent today, in US dollars.
func (s *Spend) Today() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rollLocked()
	return s.today.USD
}

// Cap is the most a day may cost, in US dollars.
func (s *Spend) Cap() float64 { return s.cap }
