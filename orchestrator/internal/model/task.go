package model

import "fmt"

type Task struct {
	ID            TaskID
	Sprint        SprintID
	Title         string
	Role          Role
	Status        Status
	DependsOn     []TaskID
	StatementPath string
	ReportPath    string
	TargetApps    []string
	TestCases     []string
}

func (task Task) Validate() error {
	if err := task.Sprint.Validate(); err != nil {
		return err
	}
	if err := task.ID.Validate(); err != nil {
		return err
	}
	if err := task.Role.Validate(); err != nil {
		return err
	}
	if err := task.Status.Validate(); err != nil {
		return err
	}
	seen := make(map[TaskID]struct{}, len(task.DependsOn))
	for _, dependency := range task.DependsOn {
		if err := dependency.Validate(); err != nil {
			return fmt.Errorf("invalid dependency: %w", err)
		}
		if dependency == task.ID {
			return fmt.Errorf("task %s depends on itself", task.ID)
		}
		if _, ok := seen[dependency]; ok {
			return fmt.Errorf("duplicate dependency %s", dependency)
		}
		seen[dependency] = struct{}{}
	}
	return nil
}
