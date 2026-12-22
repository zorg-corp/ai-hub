package model

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

var (
	sprintIDPattern = regexp.MustCompile(`^sprint-[0-9]{2,}$`)
	taskIDPattern   = regexp.MustCompile(`^[0-9]{4,}$`)
)

type SprintID string

type TaskID string

func (id SprintID) Validate() error {
	if !sprintIDPattern.MatchString(string(id)) {
		return fmt.Errorf("invalid sprint id %q", string(id))
	}
	return nil
}

func ParseSprintID(value string) (SprintID, error) {
	id := SprintID(value)
	if err := id.Validate(); err != nil {
		return "", err
	}
	return id, nil
}

func (id TaskID) Validate() error {
	if !taskIDPattern.MatchString(string(id)) {
		return fmt.Errorf("invalid task id %q", string(id))
	}
	return nil
}

func ParseTaskID(value string) (TaskID, error) {
	id := TaskID(value)
	if err := id.Validate(); err != nil {
		return "", err
	}
	return id, nil
}

func ParseTaskRef(sprint SprintID, ref string) (TaskID, error) {
	if err := sprint.Validate(); err != nil {
		return "", err
	}
	if ref == "" {
		return "", errors.New("empty task reference")
	}
	if path.IsAbs(ref) {
		return "", fmt.Errorf("invalid task reference %q: absolute path", ref)
	}
	if strings.ContainsAny(ref, "\\\x00") {
		return "", fmt.Errorf("invalid task reference %q", ref)
	}
	if path.Clean(ref) != ref {
		return "", fmt.Errorf("invalid task reference %q: path traversal", ref)
	}
	parts := strings.Split(ref, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("invalid task reference %q: path traversal", ref)
		}
	}
	if len(parts) != 2 {
		return "", fmt.Errorf("invalid task reference %q: expected <sprint>/<task>", ref)
	}
	if parts[0] != string(sprint) {
		return "", fmt.Errorf("task reference %q belongs to another sprint, expected %s", ref, sprint)
	}
	return ParseTaskID(parts[1])
}
