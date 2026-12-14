package setting

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	goahocorasick "github.com/anknown/ahocorasick"
)

const ContentFilterOption = "ContentFilter"

type ContentFilterRule struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"`
}

type ContentFilterConfig struct {
	Enabled       bool                `json:"enabled"`
	Mode          string              `json:"mode"`
	UserIDs       []int               `json:"user_ids"` // nil means all users; an empty list matches nobody.
	AllChannels   bool                `json:"all_channels"`
	ChannelIDs    []int               `json:"channel_ids"`
	AllModels     bool                `json:"all_models"`
	ModelFamilies []string            `json:"model_families"`
	Models        []string            `json:"models"`
	Rules         []ContentFilterRule `json:"rules"`
}

// Published snapshots are immutable. Requests retain one snapshot across retries.
type ContentFilterSnapshot struct {
	Config   ContentFilterConfig
	Version  string
	raw      string
	ac       *goahocorasick.Machine
	words    *regexp.Regexp
	maxWord  int
	rules    map[string]string
	channels map[int]bool
	users    map[int]bool
	models   map[string]bool
}

var contentFilterSnapshot atomic.Pointer[ContentFilterSnapshot]
var contentFilterEnglishPhrase = regexp.MustCompile(`^[A-Za-z0-9_][\x20-\x7e]*[A-Za-z0-9_]$|^[A-Za-z0-9_]$`)
var contentFilterOpenAIReasoningModel = regexp.MustCompile(`^(?:x-)?o[134](?:-|$)`)

func CurrentContentFilter() *ContentFilterSnapshot {
	return contentFilterSnapshot.Load()
}

func ParseContentFilter(raw string) (*ContentFilterSnapshot, error) {
	if len(raw) > 2<<20 {
		return nil, fmt.Errorf("content filter configuration exceeds 2 MiB")
	}
	s := &ContentFilterSnapshot{raw: raw, channels: map[int]bool{}, models: map[string]bool{}, rules: map[string]string{}}
	if err := common.UnmarshalJsonStr(raw, &s.Config); err != nil {
		return nil, fmt.Errorf("invalid content filter configuration: %w", err)
	}
	cfg := &s.Config
	if cfg.Mode != "block" && cfg.Mode != "observe" {
		return nil, fmt.Errorf("content filter mode must be block or observe")
	}
	if len(cfg.Rules) > 5000 || len(cfg.Models) > 10000 || len(cfg.ChannelIDs) > 10000 || len(cfg.UserIDs) > 10000 {
		return nil, fmt.Errorf("content filter configuration has too many entries")
	}
	if cfg.UserIDs != nil {
		s.users = make(map[int]bool, len(cfg.UserIDs))
		for _, id := range cfg.UserIDs {
			if id <= 0 || int64(id) > 1<<53-1 {
				return nil, fmt.Errorf("user IDs must be positive safe integers")
			}
			s.users[id] = true
		}
	}
	for _, id := range cfg.ChannelIDs {
		if id <= 0 {
			return nil, fmt.Errorf("channel IDs must be positive")
		}
		s.channels[id] = true
	}
	for _, family := range cfg.ModelFamilies {
		if !slices.Contains([]string{"gpt", "claude", "gemini"}, family) {
			return nil, fmt.Errorf("unsupported model family: %s", family)
		}
	}
	for _, model := range cfg.Models {
		if strings.TrimSpace(model) == "" || len(model) > 256 {
			return nil, fmt.Errorf("invalid model name")
		}
		s.models[strings.ToLower(model)] = true
	}
	var patterns [][]rune
	var words []string
	ids := map[string]bool{}
	for i := range cfg.Rules {
		r := &cfg.Rules[i]
		r.Text = strings.TrimSpace(r.Text)
		if r.ID == "" {
			r.ID = fmt.Sprintf("rule-%d", i+1)
		}
		if len(r.ID) > 64 || ids[r.ID] {
			return nil, fmt.Errorf("rule IDs must be unique and at most 64 bytes")
		}
		ids[r.ID] = true
		if r.Text == "" || utf8.RuneCountInString(r.Text) > 512 {
			return nil, fmt.Errorf("rule %s must contain 1 to 512 characters", r.ID)
		}
		if r.Mode != "substring" && r.Mode != "word" {
			return nil, fmt.Errorf("rule %s has an invalid match mode", r.ID)
		}
		if !r.Enabled {
			continue
		}
		text := strings.ToLower(r.Text)
		key := r.Mode + ":" + text
		if _, exists := s.rules[key]; exists {
			continue
		}
		s.rules[key] = r.ID
		if r.Mode == "word" {
			// RE2 word boundaries are ASCII; do not silently apply them to CJK.
			if !contentFilterEnglishPhrase.MatchString(text) {
				return nil, fmt.Errorf("rule %s: whole-word matching requires an English word or phrase", r.ID)
			}
			words = append(words, regexp.QuoteMeta(text))
			continue
		}
		pattern := []rune(text)
		patterns = append(patterns, pattern)
		s.maxWord = max(s.maxWord, len(pattern))
	}
	if len(patterns) > 0 {
		s.ac = new(goahocorasick.Machine)
		if err := s.ac.Build(patterns); err != nil {
			return nil, fmt.Errorf("cannot compile content filter: %w", err)
		}
	}
	if len(words) > 0 {
		var err error
		s.words, err = regexp.Compile(`(?i)\b(?:` + strings.Join(words, "|") + `)\b`)
		if err != nil {
			return nil, fmt.Errorf("cannot compile whole-word rules: %w", err)
		}
	}
	s.Version = fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))[:12]
	return s, nil
}

func ApplyContentFilter(raw string) error {
	if current := CurrentContentFilter(); current != nil && current.raw == raw {
		return nil
	}
	snapshot, err := ParseContentFilter(raw)
	if err != nil {
		return err
	}
	contentFilterSnapshot.Store(snapshot)
	return nil
}

func (s *ContentFilterSnapshot) Applies(channelID int, model string) bool {
	if !s.IncludesChannel(channelID) {
		return false
	}
	if s.Config.AllModels {
		return true
	}
	model = strings.ToLower(model)
	if s.models[model] {
		return true
	}
	// Provider-qualified names and public aliases can be selected explicitly.
	if i := strings.LastIndex(model, "/"); i >= 0 {
		model = model[i+1:]
	}
	for _, family := range s.Config.ModelFamilies {
		if strings.HasPrefix(model, family+"-") || strings.HasPrefix(model, "x-"+family+"-") || (family == "gpt" && (strings.HasPrefix(model, "chatgpt-") || strings.HasPrefix(model, "codex") || contentFilterOpenAIReasoningModel.MatchString(model))) {
			return true
		}
	}
	return false
}

func (s *ContentFilterSnapshot) IncludesChannel(channelID int) bool {
	return s != nil && s.Config.Enabled && len(s.rules) > 0 && (s.Config.AllChannels || s.channels[channelID])
}

func (s *ContentFilterSnapshot) IncludesUser(userID int) bool {
	return s != nil && (s.users == nil || s.users[userID])
}

func (s *ContentFilterSnapshot) Match(text string) string {
	if s == nil || text == "" {
		return ""
	}
	if s.ac != nil {
		// Fixed scratch space and overlap keep long text bounded without dropping
		// matches at chunk boundaries. No full-text lowercase/rune copy is made.
		var buffer [4096]rune
		n := 0
		for _, r := range text {
			buffer[n] = unicode.ToLower(r)
			n++
			if n == len(buffer) {
				if hits := s.ac.MultiPatternSearch(buffer[:n], true); len(hits) > 0 {
					return s.rules["substring:"+string(hits[0].Word)]
				}
				n = copy(buffer[:], buffer[n-s.maxWord+1:n])
			}
		}
		if hits := s.ac.MultiPatternSearch(buffer[:n], true); len(hits) > 0 {
			return s.rules["substring:"+string(hits[0].Word)]
		}
	}
	if s.words != nil {
		if match := s.words.FindString(text); match != "" {
			if id := s.rules["word:"+strings.ToLower(match)]; id != "" {
				return id
			}
			for _, rule := range s.Config.Rules {
				if rule.Enabled && rule.Mode == "word" && strings.EqualFold(rule.Text, match) {
					return rule.ID
				}
			}
		}
	}
	return ""
}
