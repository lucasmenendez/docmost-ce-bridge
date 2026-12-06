package bridge

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestCommentContent(t *testing.T) {
	blocks := func(n int) string {
		parts := make([]string, n)
		for i := range parts {
			parts[i] = "paragraph"
		}
		return strings.Join(parts, "\n\n")
	}

	cases := []struct {
		name string
		text string
		want string
	}{
		{
			name: "single paragraph",
			text: "Hello",
			want: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"Hello"}]}]}`,
		},
		{
			name: "paragraphs separated by blank line",
			text: "First\n\nSecond",
			want: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"First"}]},{"type":"paragraph","content":[{"type":"text","text":"Second"}]}]}`,
		},
		{
			name: "single line break is a hard break",
			text: "First\nSecond",
			want: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"First"},{"type":"hardBreak"},{"type":"text","text":"Second"}]}]}`,
		},
		{
			name: "crlf is a hard break",
			text: "First\r\nSecond",
			want: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"First"},{"type":"hardBreak"},{"type":"text","text":"Second"}]}]}`,
		},
		{
			name: "tabs become four spaces",
			text: "a\tb",
			want: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"a    b"}]}]}`,
		},
		{
			name: "extra blank lines collapse and empty blocks are dropped",
			text: "\n\nFirst\n\n\n\nSecond\n\n\n",
			want: `{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"First"}]},{"type":"paragraph","content":[{"type":"text","text":"Second"}]}]}`,
		},
		{
			name: "block limit is inclusive",
			text: blocks(500),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := commentContent(tc.text)
			if err != nil {
				t.Fatalf("commentContent: %v", err)
			}
			if tc.want != "" && got != tc.want {
				t.Fatalf("content = %s, want %s", got, tc.want)
			}
			var doc pmWriteNode
			if err := json.Unmarshal([]byte(got), &doc); err != nil {
				t.Fatalf("content is not valid JSON: %v", err)
			}
			if doc.Type != "doc" {
				t.Fatalf("doc type = %q, want doc", doc.Type)
			}
		})
	}

	t.Run("rejects empty text", func(t *testing.T) {
		for _, text := range []string{"", "   ", "\n\n\n"} {
			if _, err := commentContent(text); !errors.Is(err, ErrValidation) {
				t.Fatalf("commentContent(%q) err = %v, want ErrValidation", text, err)
			}
		}
	})

	t.Run("rejects too many blocks", func(t *testing.T) {
		if _, err := commentContent(blocks(501)); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})

	t.Run("rejects control characters", func(t *testing.T) {
		if _, err := commentContent("hello\x00world"); !errors.Is(err, ErrValidation) {
			t.Fatalf("err = %v, want ErrValidation", err)
		}
	})
}

func TestValidateCommentTextLimit(t *testing.T) {
	svc := New(&fakeClient{}, Options{}, nil)
	if _, err := svc.validateCommentText(strings.Repeat("a", 10000)); err != nil {
		t.Fatalf("10000 runes: %v", err)
	}
	if _, err := svc.validateCommentText(strings.Repeat("a", 10001)); !errors.Is(err, ErrValidation) {
		t.Fatalf("10001 runes err = %v, want ErrValidation", err)
	}
	// Length is measured after CRLF and tab normalization, in runes.
	got, err := svc.validateCommentText("a\r\nb\tc")
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got != "a\nb    c" {
		t.Fatalf("normalized = %q, want %q", got, "a\nb    c")
	}
}
