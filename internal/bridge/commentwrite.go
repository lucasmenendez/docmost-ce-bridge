package bridge

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxCommentBlocks = 500

// pmWriteNode is the minimal ProseMirror node written upstream. It is kept
// separate from pmNode (read projection) so null attrs/content are not emitted.
type pmWriteNode struct {
	Type    string         `json:"type"`
	Text    string         `json:"text,omitempty"`
	Attrs   map[string]any `json:"attrs,omitempty"`
	Content []pmWriteNode  `json:"content,omitempty"`
}

var blankLinesPattern = regexp.MustCompile(`\n{3,}`)

// normalizeCommentInput turns plain text into the canonical form accepted by
// commentContent: LF line endings, four-space tabs, no control characters,
// no trailing spaces and at most one blank line between paragraphs.
func normalizeCommentInput(text string) (string, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")

	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r == '\n':
			b.WriteByte('\n')
		case unicode.IsControl(r):
			return "", validationError("text must not contain control characters")
		default:
			b.WriteRune(r)
		}
	}

	lines := strings.Split(b.String(), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	text = blankLinesPattern.ReplaceAllString(strings.Join(lines, "\n"), "\n\n")
	text = strings.TrimSpace(text)
	if text == "" {
		return "", validationError("text is required")
	}
	return text, nil
}

// validateCommentText normalizes the input and bounds it by runes.
func (s *Service) validateCommentText(text string) (string, error) {
	normalized, err := normalizeCommentInput(text)
	if err != nil {
		return "", err
	}
	limit := s.limits().MaxCommentLength
	if utf8.RuneCountInString(normalized) > limit {
		return "", validationError("text must be at most %d characters", limit)
	}
	if len(strings.Split(normalized, "\n\n")) > maxCommentBlocks {
		return "", validationError("text must be at most %d paragraphs", maxCommentBlocks)
	}
	return normalized, nil
}

// commentContent builds the ProseMirror document sent upstream, serialized as
// a JSON string. Paragraphs are separated by blank lines; single breaks become
// hard breaks.
func commentContent(text string) (string, error) {
	normalized, err := normalizeCommentInput(text)
	if err != nil {
		return "", err
	}
	blocks := strings.Split(normalized, "\n\n")
	if len(blocks) > maxCommentBlocks {
		return "", validationError("text must be at most %d paragraphs", maxCommentBlocks)
	}

	paragraphs := make([]pmWriteNode, 0, len(blocks))
	for _, block := range blocks {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		lines := strings.Split(block, "\n")
		inline := make([]pmWriteNode, 0, len(lines)*2-1)
		for i, line := range lines {
			if i > 0 {
				inline = append(inline, pmWriteNode{Type: "hardBreak"})
			}
			inline = append(inline, pmWriteNode{Type: "text", Text: line})
		}
		paragraphs = append(paragraphs, pmWriteNode{Type: "paragraph", Content: inline})
	}
	if len(paragraphs) == 0 {
		return "", validationError("text is required")
	}

	raw, err := json.Marshal(pmWriteNode{Type: "doc", Content: paragraphs})
	if err != nil {
		return "", ErrInternal
	}
	return string(raw), nil
}
