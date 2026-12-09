package llm

import (
	"encoding/json"
	"testing"
)

// TestBuildBodyMessageCacheBreakpoint pins the onda-21 cache fix at the wire:
// CacheBreakpointMsg stamps an ephemeral cache_control on the LAST content
// block of that message only; out-of-range and -1 stamp nothing; the caller's
// history is never mutated (copy-on-write), so replayed turns stay clean.
func TestBuildBodyMessageCacheBreakpoint(t *testing.T) {
	p := &anthropicProvider{cfg: Config{Model: "claude-test"}}
	history := []Message{
		{Role: RoleUser, Content: []ContentBlock{{Type: BlockText, Text: "round 1"}}},
		{Role: RoleAssistant, Content: []ContentBlock{{Type: BlockText, Text: "answer 1"}}},
		{Role: RoleUser, Content: []ContentBlock{{Type: BlockText, Text: "fresh volatile turn"}}},
	}
	req := CompletionRequest{
		Messages:           history,
		CacheBreakpointMsg: 1, // pin through the assistant turn; the last user turn stays fresh
	}
	body, err := p.buildBody(req, true)
	if err != nil {
		t.Fatalf("buildBody: %v", err)
	}
	var wire struct {
		Messages []struct {
			Content []struct {
				Text         string         `json:"text"`
				CacheControl map[string]any `json:"cache_control"`
			} `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatalf("decode wire: %v", err)
	}
	if len(wire.Messages) != 3 {
		t.Fatalf("wire messages = %d, want 3", len(wire.Messages))
	}
	stamped := 0
	for i, m := range wire.Messages {
		last := len(m.Content) - 1
		for j, b := range m.Content {
			has := b.CacheControl != nil
			if has {
				stamped++
				if typ, _ := b.CacheControl["type"].(string); typ != "ephemeral" {
					t.Errorf("msg %d block %d cache_control type = %v, want ephemeral", i, j, typ)
				}
			}
			if i == 1 && j == last && !has {
				t.Errorf("pinned message (assistant turn) last block lacks cache_control")
			}
			if i != 1 && has {
				t.Errorf("msg %d block %d stamped but not the pinned index", i, j)
			}
		}
	}
	if stamped != 1 {
		t.Errorf("stamped blocks = %d, want exactly 1", stamped)
	}
	// Copy-on-write: the caller's history blocks carry no breakpoint.
	for i, m := range req.Messages {
		for j, b := range m.Content {
			if b.CacheControl != nil {
				t.Errorf("caller history mutated: msg %d block %d carries cache_control", i, j)
			}
		}
	}
}

func TestBuildBodyCacheBreakpointNoop(t *testing.T) {
	p := &anthropicProvider{cfg: Config{Model: "claude-test"}}
	msgs := []Message{{Role: RoleUser, Content: []ContentBlock{{Type: BlockText, Text: "x"}}}}
	for _, idx := range []int{-1, 5} { // disabled / out of range
		body, err := p.buildBody(CompletionRequest{Messages: msgs, CacheBreakpointMsg: idx}, true)
		if err != nil {
			t.Fatalf("idx %d: %v", idx, err)
		}
		if len(body) > 0 && contains(string(body), `"cache_control"`) {
			t.Errorf("idx %d: wire carries cache_control, want none:\n%s", idx, body)
		}
	}
}

func contains(hay, needle string) bool {
	return len(hay) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(hay); i++ {
			if hay[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}
