package bridge

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestProjectCommentText(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{
			name: "paragraphs and hard break",
			raw:  `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"first"},{"type":"hardBreak"},{"type":"text","text":"second"}]},{"type":"paragraph","content":[{"type":"text","text":"third"}]}]}`,
			want: "first\nsecond\nthird",
		},
		{
			name: "list items",
			raw:  `{"type":"doc","content":[{"type":"bulletList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]}]},{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"two"}]}]}]}]}`,
			want: "one\n\ntwo",
		},
		{
			name: "task items",
			raw:  `{"type":"doc","content":[{"type":"taskList","content":[{"type":"taskItem","attrs":{"checked":true},"content":[{"type":"paragraph","content":[{"type":"text","text":"done"}]}]},{"type":"taskItem","attrs":{"checked":false},"content":[{"type":"paragraph","content":[{"type":"text","text":"todo"}]}]}]}]}`,
			want: "[x] done\n\n[ ] todo",
		},
		{
			name: "code block",
			raw:  `{"type":"doc","content":[{"type":"codeBlock","content":[{"type":"text","text":"alpha\nbeta"}]}]}`,
			want: "alpha\nbeta",
		},
		{
			name: "mention with label",
			raw:  `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"hi "},{"type":"mention","attrs":{"label":"Ada","entityId":"u1"}}]}]}`,
			want: "hi @Ada",
		},
		{
			name: "mention fallback to entity id",
			raw:  `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"mention","attrs":{"label":"","entityId":"u9"}}]}]}`,
			want: "@u9",
		},
		{
			name: "image with alt",
			raw:  `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"image","attrs":{"alt":"diagram","src":"x"}}]}]}`,
			want: "[image: diagram]",
		},
		{
			name: "image without alt",
			raw:  `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"image","attrs":{"src":"x"}}]}]}`,
			want: "[image]",
		},
		{
			name: "control characters stripped",
			raw:  `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a\u0000b\tc"}]}]}`,
			want: "ab c",
		},
		{
			name: "invalid json",
			raw:  `{`,
			want: "",
		},
		{
			name: "empty",
			raw:  ``,
			want: "",
		},
		{
			name: "null",
			raw:  `null`,
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, truncated := projectCommentText(json.RawMessage(tc.raw))
			if got != tc.want {
				t.Fatalf("text = %q, want %q", got, tc.want)
			}
			if truncated {
				t.Fatalf("truncated = true, want false")
			}
		})
	}
}

func TestProjectCommentTextTruncatesByRunes(t *testing.T) {
	text := strings.Repeat("é", maxCommentTextRunes+500)
	raw, err := json.Marshal(map[string]any{
		"type": "doc",
		"content": []any{
			map[string]any{
				"type": "paragraph",
				"content": []any{
					map[string]any{"type": "text", "text": text},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got, truncated := projectCommentText(raw)
	if !truncated {
		t.Fatalf("truncated = false, want true")
	}
	if utf8.RuneCountInString(got) != maxCommentTextRunes {
		t.Fatalf("runes = %d, want %d", utf8.RuneCountInString(got), maxCommentTextRunes)
	}
	if got != strings.Repeat("é", maxCommentTextRunes) {
		t.Fatalf("text was not truncated on a rune boundary")
	}
}

func TestProjectCommentTextAtLimitIsNotTruncated(t *testing.T) {
	text := strings.Repeat("é", maxCommentTextRunes)
	raw, err := json.Marshal(map[string]any{
		"type": "doc",
		"content": []any{
			map[string]any{
				"type": "paragraph",
				"content": []any{
					map[string]any{"type": "text", "text": text},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got, truncated := projectCommentText(raw)
	if truncated {
		t.Fatalf("truncated = true, want false")
	}
	if got != text {
		t.Fatalf("text differs from input at the rune limit")
	}
}

func TestProjectCommentTextLimits(t *testing.T) {
	t.Run("depth", func(t *testing.T) {
		var node any = map[string]any{"type": "text", "text": "deep"}
		for i := 0; i < maxCommentTextDepth+10; i++ {
			node = map[string]any{"type": "blockquote", "content": []any{node}}
		}
		raw, err := json.Marshal(map[string]any{"type": "doc", "content": []any{node}})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if _, truncated := projectCommentText(raw); !truncated {
			t.Fatalf("truncated = false, want true for depth limit")
		}
	})

	t.Run("nodes", func(t *testing.T) {
		children := make([]any, maxCommentTextNodes+100)
		for i := range children {
			children[i] = map[string]any{"type": "text", "text": "a"}
		}
		raw, err := json.Marshal(map[string]any{
			"type": "doc",
			"content": []any{
				map[string]any{"type": "paragraph", "content": children},
			},
		})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		got, truncated := projectCommentText(raw)
		if !truncated {
			t.Fatalf("truncated = false, want true for node limit")
		}
		if got == "" {
			t.Fatalf("text is empty, want partial text")
		}
	})
}
