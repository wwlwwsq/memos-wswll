package ai

import (
	"encoding/json"
	"io"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/pkg/errors"
)

// maxProjectMemoryDepth bounds unwrapping a memory value that a model wrapped
// in several nested objects, lists, or encoded strings.
const maxProjectMemoryDepth = 8

// memoryWrapperKeys names the object keys that hold the memory itself, most
// preferred first. Small local models sometimes answer with a custom wrapper
// object instead of the requested "memory" field.
var memoryWrapperKeys = []string{
	"memory",
	"updatedmemory",
	"newmemory",
	"currentmemory",
	"memories",
	"summary",
	"content",
	"text",
	"result",
	"output",
	"response",
}

// parseProjectMemory turns the JSON object returned by the model into the
// plain text stored as a project's memory. Models occasionally wrap the text
// in nested objects, lists, or Python-style dict literals; those wrappers are
// unwrapped here so only the memory text is kept.
func parseProjectMemory(raw string) (string, error) {
	trimmed := strings.TrimSpace(stripMemoryCodeFence(raw))
	if trimmed == "" {
		return "", errors.Wrap(ErrUnusableResponse, "empty project memory")
	}
	value, ok := decodeMemoryValue(trimmed)
	if !ok {
		// Only a structured reply is expected. A bare reply that does not look
		// like a broken object is still usable as plain text memory.
		if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "(") {
			return "", errors.Wrap(ErrUnusableResponse, "invalid project memory response")
		}
		return limitProjectMemory(trimmed), nil
	}
	memory := strings.TrimSpace(memoryText(value, 0))
	if memory == "" {
		return "", errors.Wrap(ErrUnusableResponse, "empty project memory")
	}
	return limitProjectMemory(memory), nil
}

func limitProjectMemory(memory string) string {
	if runes := []rune(memory); len(runes) > MaxProjectMemoryRunes {
		memory = strings.TrimSpace(string(runes[:MaxProjectMemoryRunes]))
	}
	return memory
}

// normalizeStoredProjectMemory unwraps a memory value that was already stored
// before wrapped replies were handled. Unrecognized text is kept unchanged.
func normalizeStoredProjectMemory(memory string) string {
	trimmed := strings.TrimSpace(stripMemoryCodeFence(memory))
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") || strings.HasPrefix(trimmed, "(") {
		if value, ok := decodeMemoryValue(trimmed); ok {
			if cleaned := strings.TrimSpace(memoryText(value, 0)); cleaned != "" {
				return cleaned
			}
		}
	}
	return trimmed
}

// decodeMemoryValue decodes JSON first and falls back to a lenient Python
// literal parser for dicts written with single quotes.
func decodeMemoryValue(text string) (any, bool) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil, false
	}
	if value, ok := decodeJSONValue(trimmed); ok {
		return value, true
	}
	return parsePythonLiteral(trimmed)
}

func decodeJSONValue(text string) (any, bool) {
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, false
	}
	return value, true
}

func decodeQuotedMemoryString(text string) (string, bool) {
	if len(text) < 2 || text[0] != '"' || text[len(text)-1] != '"' {
		return "", false
	}
	var decoded string
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		return "", false
	}
	return decoded, true
}

func stripMemoryCodeFence(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "```") {
		return trimmed
	}
	body := strings.TrimPrefix(trimmed, "```")
	if newline := strings.IndexByte(body, '\n'); newline >= 0 {
		body = body[newline+1:]
	} else {
		return ""
	}
	if end := strings.LastIndex(body, "```"); end >= 0 {
		body = body[:end]
	}
	return strings.TrimSpace(body)
}

func memoryText(value any, depth int) string {
	if depth > maxProjectMemoryDepth {
		return ""
	}
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return memoryStringText(typed, depth)
	case map[string]any:
		return memoryObjectText(typed, depth)
	case []any:
		return memoryListText(typed, depth)
	default:
		return memoryScalarText(value)
	}
}

func memoryStringText(text string, depth int) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || depth > maxProjectMemoryDepth {
		return trimmed
	}
	unwrapped := strings.TrimSpace(stripMemoryCodeFence(trimmed))
	if decoded, ok := decodeQuotedMemoryString(unwrapped); ok && decoded != trimmed {
		return memoryStringText(decoded, depth+1)
	}
	if strings.HasPrefix(unwrapped, "{") || strings.HasPrefix(unwrapped, "[") || strings.HasPrefix(unwrapped, "(") {
		if decoded, ok := decodeMemoryValue(unwrapped); ok {
			switch decoded.(type) {
			case map[string]any, []any:
				return memoryText(decoded, depth+1)
			}
		}
	}
	return unwrapped
}

func memoryObjectText(object map[string]any, depth int) string {
	if len(object) == 0 {
		return ""
	}
	if unwrapped, ok := unwrapMemoryObject(object, depth); ok {
		return unwrapped
	}
	return strings.Join(flattenMemoryObject(object, "", depth+1), "\n")
}

func memoryListText(items []any, depth int) string {
	if len(items) == 0 {
		return ""
	}
	if isScalarMemoryList(items) && !memoryListHasNewlines(items) {
		return strings.Join(memoryBulletLines(strings.Join(scalarMemoryList(items), "\n"), ""), "\n")
	}
	return strings.Join(flattenMemoryList(items, "", depth+1), "\n")
}

func unwrapMemoryObject(object map[string]any, depth int) (string, bool) {
	keys := sortedMemoryKeys(object)
	for _, wrapperKey := range memoryWrapperKeys {
		for _, key := range keys {
			if normalizeMemoryKey(key) != wrapperKey {
				continue
			}
			if text := strings.TrimSpace(memoryText(object[key], depth+1)); text != "" {
				return text, true
			}
		}
	}
	return "", false
}

func normalizeMemoryKey(key string) string {
	var builder strings.Builder
	for _, char := range key {
		switch char {
		case '_', '-', ' ', '\t', '\n', '\r':
			continue
		}
		builder.WriteRune(unicode.ToLower(char))
	}
	return builder.String()
}

func sortedMemoryKeys(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func flattenMemoryObject(object map[string]any, indent string, depth int) []string {
	keys := sortedMemoryKeys(object)
	lines := make([]string, 0, len(object))
	for _, key := range keys {
		value := object[key]
		label := strings.TrimSpace(key)
		switch nested := value.(type) {
		case map[string]any:
			if len(nested) == 0 {
				continue
			}
			if unwrapped, ok := unwrapMemoryObject(nested, depth); ok {
				if label != "" {
					lines = append(lines, indent+"- "+label+":")
				}
				lines = append(lines, memoryBulletLines(unwrapped, indent+"  ")...)
				continue
			}
			lines = append(lines, indent+"- "+label+":")
			lines = append(lines, flattenMemoryObject(nested, indent+"  ", depth+1)...)
		case []any:
			if len(nested) == 0 {
				continue
			}
			if isScalarMemoryList(nested) && !memoryListHasNewlines(nested) {
				joined := strings.Join(scalarMemoryList(nested), ", ")
				if joined != "" {
					lines = append(lines, indent+"- "+label+": "+joined)
				}
				continue
			}
			lines = append(lines, indent+"- "+label+":")
			lines = append(lines, flattenMemoryList(nested, indent+"  ", depth+1)...)
		default:
			text := strings.TrimSpace(memoryText(value, depth+1))
			if text == "" {
				continue
			}
			if strings.Contains(text, "\n") {
				if label != "" {
					lines = append(lines, indent+"- "+label+":")
				}
				lines = append(lines, memoryBulletLines(text, indent+"  ")...)
				continue
			}
			if label == "" {
				lines = append(lines, memoryBulletLines(text, indent)...)
				continue
			}
			lines = append(lines, indent+"- "+label+": "+text)
		}
	}
	return lines
}

func flattenMemoryList(items []any, indent string, depth int) []string {
	lines := make([]string, 0, len(items))
	for _, item := range items {
		switch nested := item.(type) {
		case map[string]any:
			if unwrapped, ok := unwrapMemoryObject(nested, depth); ok {
				lines = append(lines, memoryBulletLines(unwrapped, indent)...)
				continue
			}
			lines = append(lines, flattenMemoryObject(nested, indent, depth+1)...)
		case []any:
			lines = append(lines, flattenMemoryList(nested, indent, depth+1)...)
		default:
			lines = append(lines, memoryBulletLines(memoryText(item, depth+1), indent)...)
		}
	}
	return lines
}

func memoryBulletLines(text, indent string) []string {
	lines := make([]string, 0)
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if hasMemoryBulletPrefix(trimmed) {
			lines = append(lines, indent+trimmed)
			continue
		}
		lines = append(lines, indent+"- "+trimmed)
	}
	return lines
}

func hasMemoryBulletPrefix(line string) bool {
	for _, prefix := range []string{"- ", "* ", "• "} {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func isScalarMemoryList(items []any) bool {
	for _, item := range items {
		switch item.(type) {
		case map[string]any, []any:
			return false
		}
	}
	return true
}

func memoryListHasNewlines(items []any) bool {
	for _, item := range items {
		if strings.Contains(memoryScalarText(item), "\n") {
			return true
		}
	}
	return false
}

func scalarMemoryList(items []any) []string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text := memoryScalarText(item); text != "" {
			values = append(values, text)
		}
	}
	return values
}

func memoryScalarText(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case json.Number:
		return typed.String()
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}
