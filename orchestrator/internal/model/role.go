package model

import "fmt"

type Role string

const (
	RoleCoder            Role = "coder"
	RoleTester           Role = "tester"
	RoleReviewer         Role = "reviewer"
	RoleSecurityReviewer Role = "security-reviewer"
)

var roles = []Role{RoleCoder, RoleTester, RoleReviewer, RoleSecurityReviewer}

func Roles() []Role {
	result := make([]Role, len(roles))
	copy(result, roles)
	return result
}

func ParseRole(value string) (Role, error) {
	role := Role(value)
	if err := role.Validate(); err != nil {
		return "", err
	}
	return role, nil
}

func (role Role) Validate() error {
	for _, known := range roles {
		if role == known {
			return nil
		}
	}
	return fmt.Errorf("invalid role %q", string(role))
}

type Status string

const (
	StatusPending    Status = "pending"
	StatusInProgress Status = "in_progress"
	StatusReview     Status = "review"
	StatusDone       Status = "done"
	StatusBlocked    Status = "blocked"
)

var statuses = []Status{StatusPending, StatusInProgress, StatusReview, StatusDone, StatusBlocked}

func Statuses() []Status {
	result := make([]Status, len(statuses))
	copy(result, statuses)
	return result
}

func ParseStatus(value string) (Status, error) {
	status := Status(value)
	if err := status.Validate(); err != nil {
		return "", err
	}
	return status, nil
}

func (status Status) Validate() error {
	for _, known := range statuses {
		if status == known {
			return nil
		}
	}
	return fmt.Errorf("invalid status %q", string(status))
}
