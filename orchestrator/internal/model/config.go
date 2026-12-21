package model

type Config struct {
	ProjectID        string
	BaseBranch       string
	SprintBranch     string
	MaxWorkers       int
	MaxAttempts      int
	MaxMergeAttempts int
	Models           map[Role]string
	TimeoutsMin      map[Role]int
	Checks           [][]string
	Git              GitConfig
	Claude           ClaudeConfig
	Plan             PlanConfig
	EnvAllowlist     []string
}

type PlanConfig struct {
	Model         string
	TimeoutMin    int
	MaxIterations int
}

type GitConfig struct {
	AllowLocalCommits bool
	KeepTaskBranches  bool
}

type ClaudeConfig struct {
	ExtraArgs        []string
	AllowedTools     []string
	PermissionMode   string
	StructuredOutput bool
}
