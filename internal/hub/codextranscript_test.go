package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const codexID = "01a25bc3-b224-7f43-83e5-92c2ad9ef37b"

const (
	codexCtx   = `{"type":"turn_context","payload":{"model":"gpt-6-luna"}}`
	codexSmall = `{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":100}}}}`
	codexBig   = `{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"input_tokens":13940,"cached_input_tokens":13568}}}}`
	codexNull  = `{"type":"event_msg","payload":{"type":"token_count","info":null}}`
)

func writeCodexTranscript(t *testing.T, lines ...string) (*CodexTranscripts, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "2026", "12", "09", "rollout-2026-12-09T11-04-41-"+codexID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &CodexTranscripts{Dir: dir}, path
}

func TestCodexTranscriptStats(t *testing.T) {
	tr, _ := writeCodexTranscript(t, codexCtx, codexSmall, codexBig)
	got, ok := tr.Stats(codexID, "/home/user/sprocket-v2")
	if !ok || got.Context != 13940 || got.Model != "gpt-6-luna" {
		t.Fatalf("got %+v ok=%v", got, ok)
	}
}

func TestCodexTranscriptNullInfoFallsBack(t *testing.T) {
	tr, _ := writeCodexTranscript(t, codexCtx, codexBig, codexNull)
	got, ok := tr.Stats(codexID, "")
	if !ok || got.Context != 13940 {
		t.Fatalf("got %+v ok=%v", got, ok)
	}
}

func TestCodexTranscriptNoTokenCount(t *testing.T) {
	tr, _ := writeCodexTranscript(t, codexCtx, codexNull)
	if got, ok := tr.Stats(codexID, ""); ok {
		t.Fatalf("no usage should report nothing, got %+v", got)
	}
}

func TestCodexTranscriptRereadsOnChange(t *testing.T) {
	tr, path := writeCodexTranscript(t, codexCtx, codexSmall)
	if got, _ := tr.Stats(codexID, ""); got.Context != 100 {
		t.Fatalf("first read = %+v", got)
	}
	// Unchanged file: the cached parse is served even if the cache is poked.
	e := tr.cache[codexID]
	e.stats.Context = 1
	tr.cache[codexID] = e
	if got, _ := tr.Stats(codexID, ""); got.Context != 1 {
		t.Fatalf("unchanged file was re-read: %+v", got)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(codexBig + "\n")
	f.Close()
	later := time.Now().Add(time.Minute)
	os.Chtimes(path, later, later)
	if got, _ := tr.Stats(codexID, ""); got.Context != 13940 {
		t.Fatalf("changed file not picked up: %+v", got)
	}
}

func TestCodexTranscriptRejectsBadIDs(t *testing.T) {
	// Every id below finds a readable transcript if it reaches the glob.
	tr, path := writeCodexTranscript(t, codexCtx, codexBig)
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	day := filepath.Dir(path)
	if err := os.Mkdir(filepath.Join(day, "rollout-1-.."), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		filepath.Join(day, "rollout-1-.jsonl"),
		filepath.Join(day, "rollout-1-not-a-uuid.jsonl"),
		filepath.Join(day, "rollout-1-"+codexID+"x.jsonl"),
		filepath.Join(day, "rollout-1-..", "x.jsonl"),
	} {
		if err := os.WriteFile(p, body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"*", "../x", "", "not-a-uuid", codexID + "x"} {
		if _, ok := tr.Stats(id, ""); ok {
			t.Errorf("id %q should be refused", id)
		}
	}
	if _, ok := tr.Stats(codexID, ""); !ok {
		t.Error("a well-formed id should be read")
	}
}

// The model is named about once a turn, and a long turn pushes that line
// out of the tail.
func TestCodexTranscriptKeepsModelPastTail(t *testing.T) {
	tr, path := writeCodexTranscript(t, codexCtx, codexSmall)
	grow := func(lines ...string) TranscriptStats {
		t.Helper()
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(strings.Join(lines, "\n") + "\n")
		f.Close()
		got, _ := tr.Stats(codexID, "")
		return got
	}
	if got, _ := tr.Stats(codexID, ""); got.Model != "gpt-6-luna" {
		t.Fatalf("first read = %+v", got)
	}
	filler := `{"type":"response_item","payload":{"pad":"` + strings.Repeat("x", tailBytes) + `"}}`
	for range 2 {
		if got := grow(filler, codexBig); got.Model != "gpt-6-luna" || got.Context != 13940 {
			t.Fatalf("past the tail = %+v, want the model kept", got)
		}
	}
	if got := grow(`{"type":"turn_context","payload":{"model":"gpt-6-sol"}}`); got.Model != "gpt-6-sol" {
		t.Errorf("new turn = %+v, want the new model", got)
	}
}
