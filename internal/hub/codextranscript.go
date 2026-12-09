package hub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// CodexTranscripts reads ~/.codex/sessions/YYYY/MM/DD/rollout-<time>-<id>.jsonl.
// OpenAI does not promise the format is stable, so like Transcripts every
// failure just leaves the column blank.
type CodexTranscripts struct {
	// Dir is the sessions directory. Empty disables lookups.
	Dir string

	mu    sync.Mutex
	cache map[string]transcriptEntry
}

// DefaultCodexTranscripts reads $CODEX_HOME/sessions, else ~/.codex/sessions.
func DefaultCodexTranscripts() *CodexTranscripts {
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return &CodexTranscripts{Dir: filepath.Join(h, "sessions")}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return &CodexTranscripts{}
	}
	return &CodexTranscripts{Dir: filepath.Join(home, ".codex", "sessions")}
}

// codexIDRe gates a session id before it reaches a glob: the id comes
// from a pane option any process can write.
var codexIDRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// Stats returns the session's transcript stats, or false when there is
// nothing to report. cwd is unused: Codex files are dated, not per-project,
// so the id alone finds the file.
func (t *CodexTranscripts) Stats(sessionID, _ string) (TranscriptStats, bool) {
	if t == nil || t.Dir == "" || !codexIDRe.MatchString(sessionID) {
		return TranscriptStats{}, false
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	entry, cached := t.cache[sessionID]
	path := entry.path
	if !cached {
		matches, err := filepath.Glob(filepath.Join(t.Dir, "*", "*", "*", "rollout-*-"+sessionID+".jsonl"))
		if err != nil || len(matches) == 0 {
			return TranscriptStats{}, false
		}
		path = matches[0]
	}
	info, err := os.Stat(path)
	if err != nil {
		delete(t.cache, sessionID)
		return TranscriptStats{}, false
	}
	if cached && info.ModTime().Equal(entry.mod) && info.Size() == entry.size {
		return entry.stats, entry.ok
	}
	stats, ok := codexTailStats(path)
	if stats.Model == "" {
		// Named about once a turn, so a long turn pushes it out of the tail.
		stats.Model = entry.stats.Model
	}
	if t.cache == nil {
		t.cache = map[string]transcriptEntry{}
	}
	t.cache[sessionID] = transcriptEntry{
		path: path, mod: info.ModTime(), size: info.Size(), stats: stats, ok: ok,
	}
	return stats, ok
}

// codexLine is the subset of a rollout record we read.
type codexLine struct {
	Type    string `json:"type"`
	Payload struct {
		Type  string `json:"type"`
		Model string `json:"model"`
		Info  *struct {
			Last struct {
				Input int `json:"input_tokens"`
			} `json:"last_token_usage"`
		} `json:"info"`
	} `json:"payload"`
}

// codexTailStats takes the newest token count that carries usage (a
// null info falls back to the one before) and the newest model named.
// input_tokens already includes cached tokens.
func codexTailStats(path string) (TranscriptStats, bool) {
	lines, ok := tailLines(path)
	if !ok {
		return TranscriptStats{}, false
	}
	var s TranscriptStats
	found := false
	for i := len(lines) - 1; i >= 0 && (!found || s.Model == ""); i-- {
		var l codexLine
		if json.Unmarshal([]byte(lines[i]), &l) != nil {
			continue
		}
		switch {
		case l.Type == "event_msg" && l.Payload.Type == "token_count" && !found:
			if l.Payload.Info != nil && l.Payload.Info.Last.Input > 0 {
				s.Context = l.Payload.Info.Last.Input
				found = true
			}
		case l.Type == "turn_context" && s.Model == "":
			s.Model = l.Payload.Model
		}
	}
	return s, found
}
