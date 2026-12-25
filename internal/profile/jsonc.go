package profile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

var (
	utf8BOM = []byte{0xEF, 0xBB, 0xBF}
	// ErrEmptyJSON indicates a file contains only whitespace, BOM, or comments.
	ErrEmptyJSON = errors.New("empty JSON document")
)

// StripJSONC strips a UTF-8 BOM, // line comments, /* */ block comments, and
// trailing commas outside JSON string literals. Line breaks are preserved so
// syntax error offsets remain easy to map.
func StripJSONC(raw []byte) []byte {
	src := bytes.TrimPrefix(raw, utf8BOM)
	noComments := stripJSONComments(src)
	return stripTrailingCommas(noComments)
}

func stripJSONComments(src []byte) []byte {
	out := make([]byte, 0, len(src))
	inString := false
	escaped := false
	inLineComment := false
	inBlockComment := false

	for i := 0; i < len(src); i++ {
		c := src[i]

		if inLineComment {
			if c == '\n' {
				inLineComment = false
				out = append(out, c)
			}
			continue
		}

		if inBlockComment {
			if c == '\n' {
				out = append(out, c)
				continue
			}
			if c == '*' && i+1 < len(src) && src[i+1] == '/' {
				inBlockComment = false
				i++
			}
			continue
		}

		if inString {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}

		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}

		if c == '/' && i+1 < len(src) {
			next := src[i+1]
			if next == '/' {
				inLineComment = true
				i++
				continue
			}
			if next == '*' {
				inBlockComment = true
				i++
				continue
			}
		}

		out = append(out, c)
	}

	return out
}

func stripTrailingCommas(src []byte) []byte {
	out := make([]byte, 0, len(src))
	inString := false
	escaped := false

	for i := 0; i < len(src); i++ {
		c := src[i]

		if inString {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}

		if c == '"' {
			inString = true
			out = append(out, c)
			continue
		}

		if c == ',' {
			j := i + 1
			for j < len(src) && isJSONWhitespace(src[j]) {
				j++
			}
			if j < len(src) && (src[j] == '}' || src[j] == ']') {
				continue
			}
		}

		out = append(out, c)
	}

	return out
}

func isJSONWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

// SanitizeJSONError returns a structural error description without echoing raw
// file content or potential secret values.
func SanitizeJSONError(raw []byte, err error) string {
	var synErr *json.SyntaxError
	if errors.As(err, &synErr) {
		line, col := offsetToLineCol(raw, synErr.Offset)
		return fmt.Sprintf("invalid JSON at line %d, column %d", line, col)
	}
	var typeErr *json.UnmarshalTypeError
	if errors.As(err, &typeErr) {
		line, col := offsetToLineCol(raw, typeErr.Offset)
		return fmt.Sprintf("invalid JSON value type at line %d, column %d", line, col)
	}
	if errors.Is(err, ErrEmptyJSON) {
		return "empty JSON document"
	}
	return "invalid JSON syntax"
}

func offsetToLineCol(src []byte, offset int64) (line, col int) {
	line = 1
	col = 1
	if offset <= 0 {
		return line, col
	}
	limit := int(offset) - 1
	if limit > len(src) {
		limit = len(src)
	}
	for i := 0; i < limit; i++ {
		if src[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return line, col
}

// ParseJSONC unmarshals raw JSON/JSONC bytes into dst, returning ErrEmptyJSON
// when the document has no JSON value after stripping BOM and comments.
func ParseJSONC(raw []byte, dst any) error {
	cleaned := StripJSONC(raw)
	if len(strings.TrimSpace(string(cleaned))) == 0 {
		return ErrEmptyJSON
	}
	return json.Unmarshal(cleaned, dst)
}
