package bridge

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validationError(format string, args ...any) *Error {
	return withMessage(ErrValidation, fmt.Sprintf(format, args...))
}

func validateID(field, value string) error {
	if value == "" {
		return validationError("%s is required", field)
	}
	if !uuidPattern.MatchString(value) {
		return validationError("%s must be a valid UUID", field)
	}
	return nil
}

func validateOptionalID(field, value string) error {
	if value == "" {
		return nil
	}
	return validateID(field, value)
}

func validateTitle(title string) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", validationError("title is required")
	}
	if utf8.RuneCountInString(title) > 255 {
		return "", validationError("title must be at most 255 characters")
	}
	for _, r := range title {
		if unicode.IsControl(r) {
			return "", validationError("title must not contain control characters")
		}
	}
	return title, nil
}

func (s *Service) validateContent(content string) error {
	if len(content) > s.limits().MaxContentLength {
		return withMessage(ErrTooLarge, "content exceeds the maximum size")
	}
	return nil
}

func validateReadFormat(format ContentFormat) (ContentFormat, error) {
	if format == "" {
		return FormatMarkdown, nil
	}
	switch format {
	case FormatMarkdown, FormatHTML, FormatJSON:
		return format, nil
	default:
		return "", validationError("format must be one of markdown, html or json")
	}
}

func validateWriteFormat(format ContentFormat) (ContentFormat, error) {
	if format == "" {
		return FormatMarkdown, nil
	}
	if format != FormatMarkdown {
		return "", validationError("only markdown is supported for writes")
	}
	return format, nil
}

func validateOperation(op ContentOperation) (ContentOperation, error) {
	if op == "" {
		return OperationAppend, nil
	}
	switch op {
	case OperationAppend, OperationPrepend, OperationReplace:
		return op, nil
	default:
		return "", validationError("operation must be append, prepend or replace")
	}
}

func (s *Service) pageSize(limit int) (int, error) {
	if limit == 0 {
		return s.limits().DefaultPageSize, nil
	}
	if limit < 0 {
		return 0, validationError("limit must not be negative")
	}
	if limit > s.limits().MaxPageSize {
		return 0, validationError("limit must be at most %d", s.limits().MaxPageSize)
	}
	return limit, nil
}

func (s *Service) searchSize(limit int) (int, error) {
	if limit == 0 {
		return s.limits().DefaultSearch, nil
	}
	if limit < 0 {
		return 0, validationError("limit must not be negative")
	}
	if limit > s.limits().MaxSearch {
		return 0, validationError("limit must be at most %d", s.limits().MaxSearch)
	}
	return limit, nil
}

func validateCursor(cursor string) (string, error) {
	cursor = strings.TrimSpace(cursor)
	if cursor == "" {
		return "", nil
	}
	if len(cursor) > 2048 {
		return "", validationError("cursor must be at most 2048 bytes")
	}
	for _, r := range cursor {
		if unicode.IsControl(r) {
			return "", validationError("cursor must not contain control characters")
		}
	}
	return cursor, nil
}

func (s *Service) offset(offset int) (int, error) {
	if offset < 0 {
		return 0, validationError("offset must not be negative")
	}
	if offset > s.limits().MaxOffset {
		return 0, validationError("offset must be at most %d", s.limits().MaxOffset)
	}
	return offset, nil
}

func validateQuery(query string) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", validationError("query is required")
	}
	if utf8.RuneCountInString(query) > 1024 {
		return "", validationError("query must be at most 1024 characters")
	}
	return query, nil
}
