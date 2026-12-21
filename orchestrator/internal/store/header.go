package store

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type HeaderPatch map[string]any

func splitFrontMatter(data []byte) ([]byte, []byte, error) {
	if len(data) == 0 {
		return nil, nil, errors.New("store: empty task file")
	}
	start := 0
	lineNumber := 0
	headerStart := 0
	for start <= len(data) {
		lineEnd := bytes.IndexByte(data[start:], '\n')
		line := data[start:]
		next := len(data)
		if lineEnd >= 0 {
			line = data[start : start+lineEnd]
			next = start + lineEnd + 1
		}
		line = bytes.TrimSuffix(line, []byte("\r"))
		if lineNumber == 0 {
			if !bytes.Equal(line, []byte("---")) {
				return nil, nil, errors.New("store: task file has no front matter")
			}
			headerStart = next
		} else if bytes.Equal(line, []byte("---")) {
			return data[headerStart:start], data[next:], nil
		}
		if lineEnd < 0 {
			break
		}
		lineNumber++
		start = next
	}
	return nil, nil, errors.New("store: task file has unterminated front matter")
}

func renderFrontMatter(header []byte, body []byte) []byte {
	var buffer bytes.Buffer
	buffer.Grow(len(header) + len(body) + 8)
	buffer.WriteString("---\n")
	buffer.Write(header)
	if len(header) > 0 && header[len(header)-1] != '\n' {
		buffer.WriteByte('\n')
	}
	buffer.WriteString("---\n")
	buffer.Write(body)
	return buffer.Bytes()
}

func parseHeaderNode(header []byte) (*yaml.Node, error) {
	if len(bytes.TrimSpace(header)) == 0 {
		return nil, errors.New("store: empty task header")
	}
	var document yaml.Node
	if err := yaml.Unmarshal(header, &document); err != nil {
		return nil, fmt.Errorf("store: parse task header: %w", err)
	}
	root, err := headerMapping(&document)
	if err != nil {
		return nil, err
	}
	if root.Kind != yaml.MappingNode {
		return nil, errors.New("store: task header is not a mapping")
	}
	return &document, nil
}

func headerMapping(document *yaml.Node) (*yaml.Node, error) {
	if document.Kind != yaml.DocumentNode || len(document.Content) != 1 {
		return nil, errors.New("store: invalid task header document")
	}
	return document.Content[0], nil
}

func applyPatch(document *yaml.Node, patch HeaderPatch) error {
	root, err := headerMapping(document)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(patch))
	for key := range patch {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := patch[key]
		index := findKey(root, key)
		if value == nil {
			if index >= 0 {
				root.Content = append(root.Content[:index], root.Content[index+2:]...)
			}
			continue
		}
		encoded, err := encodeValue(value)
		if err != nil {
			return err
		}
		if index >= 0 {
			existing := root.Content[index+1]
			encoded.HeadComment = existing.HeadComment
			encoded.LineComment = existing.LineComment
			encoded.FootComment = existing.FootComment
			if encoded.Kind == yaml.ScalarNode && existing.Kind == yaml.ScalarNode {
				encoded.Style = existing.Style
			}
			root.Content[index+1] = encoded
			continue
		}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, encoded)
	}
	return nil
}

func validatePatch(patch HeaderPatch) error {
	for key, value := range patch {
		if strings.TrimSpace(key) == "" {
			return errors.New("store: empty task header key")
		}
		switch key {
		case "status":
			if value == nil {
				return errors.New("store: status cannot be removed from task header")
			}
			if _, err := statusValue(value); err != nil {
				return err
			}
		case "active_agent", "report_path", "statement_path", "title":
			if value == nil {
				continue
			}
			if _, ok := value.(string); !ok {
				return fmt.Errorf("store: task header key %q requires a string value", key)
			}
		case "id", "sprint", "role":
			if value == nil {
				return fmt.Errorf("store: task header key %q cannot be removed", key)
			}
		}
	}
	return nil
}

func statusValue(value any) (model.Status, error) {
	switch typed := value.(type) {
	case model.Status:
		if err := typed.Validate(); err != nil {
			return "", fmt.Errorf("store: invalid status: %w", err)
		}
		return typed, nil
	case string:
		status, err := model.ParseStatus(typed)
		if err != nil {
			return "", fmt.Errorf("store: invalid status: %w", err)
		}
		return status, nil
	default:
		return "", fmt.Errorf("store: invalid status value type %T", value)
	}
}

func encodeValue(value any) (*yaml.Node, error) {
	node := &yaml.Node{}
	if err := node.Encode(value); err != nil {
		return nil, fmt.Errorf("store: encode task header value: %w", err)
	}
	return node, nil
}

func findKey(mapping *yaml.Node, key string) int {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			return index
		}
	}
	return -1
}

func marshalHeader(document *yaml.Node) ([]byte, error) {
	encoded, err := yaml.Marshal(document)
	if err != nil {
		return nil, fmt.Errorf("store: encode task header: %w", err)
	}
	return encoded, nil
}
