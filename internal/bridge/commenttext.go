package bridge

import (
	"encoding/json"
	"strings"
	"unicode"
)

const (
	maxCommentTextRunes = 4000
	maxCommentTextNodes = 4096
	maxCommentTextDepth = 64
)

type pmNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text"`
	Attrs   map[string]any `json:"attrs"`
	Content []pmNode       `json:"content"`
}

type projectionState struct {
	nodes     int
	truncated bool
}

// projectCommentText flattens a ProseMirror document into bounded plain text.
// It is a projection, not a Markdown converter. Invalid input yields no text.
func projectCommentText(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	var root pmNode
	if err := json.Unmarshal(raw, &root); err != nil {
		return "", false
	}
	var b strings.Builder
	st := projectionState{}
	writeCommentNode(&b, root, 0, &st)
	text, truncated := normalizeCommentText(b.String())
	return text, truncated || st.truncated
}

func writeCommentNode(b *strings.Builder, n pmNode, depth int, st *projectionState) {
	if depth > maxCommentTextDepth || st.nodes >= maxCommentTextNodes {
		st.truncated = true
		return
	}
	st.nodes++

	switch n.Type {
	case "text":
		b.WriteString(n.Text)
		return
	case "hardBreak":
		b.WriteByte('\n')
		return
	case "mention":
		if label, _ := n.Attrs["label"].(string); label != "" {
			b.WriteByte('@')
			b.WriteString(label)
		} else if id, _ := n.Attrs["entityId"].(string); id != "" {
			b.WriteByte('@')
			b.WriteString(id)
		}
		return
	case "image":
		if alt, _ := n.Attrs["alt"].(string); strings.TrimSpace(alt) != "" {
			b.WriteString("[image: ")
			b.WriteString(strings.TrimSpace(alt))
			b.WriteByte(']')
		} else {
			b.WriteString("[image]")
		}
		b.WriteByte('\n')
		return
	case "taskItem":
		if checked, _ := n.Attrs["checked"].(bool); checked {
			b.WriteString("[x] ")
		} else {
			b.WriteString("[ ] ")
		}
	}

	for _, child := range n.Content {
		writeCommentNode(b, child, depth+1, st)
	}

	switch n.Type {
	case "paragraph", "heading", "blockquote", "codeBlock", "listItem", "taskItem", "tableRow":
		b.WriteByte('\n')
	case "tableCell", "tableHeader":
		b.WriteByte(' ')
	}
}

// normalizeCommentText strips control characters, collapses runs of blank
// lines and truncates by runes so multibyte text is never split.
func normalizeCommentText(s string) (string, bool) {
	var b strings.Builder
	b.Grow(len(s))
	lines := strings.Split(s, "\n")
	prevBlank := false
	for _, line := range lines {
		var cleaned strings.Builder
		for _, r := range line {
			switch {
			case r == '\t':
				cleaned.WriteByte(' ')
			case r == '\r':
				// drop
			case unicode.IsControl(r):
				// drop
			default:
				cleaned.WriteRune(r)
			}
		}
		line = strings.TrimRight(cleaned.String(), " ")
		if line == "" {
			if prevBlank {
				continue
			}
			prevBlank = true
		} else {
			prevBlank = false
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(line)
	}
	text := strings.TrimSpace(b.String())
	runes := []rune(text)
	if len(runes) > maxCommentTextRunes {
		return string(runes[:maxCommentTextRunes]), true
	}
	return text, false
}
