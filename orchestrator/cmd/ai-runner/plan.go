package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/config"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/plan"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/store"
)

const (
	exitAwaitingApproval = 3
	maxFeedbackFileBytes = plan.MaxPromptBytes + 4096
)

func planCommand(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	options, err := parsePlanArgs(args)
	if err != nil {
		if errors.Is(err, errHelpRequested) {
			printPlanUsage(stdout)
			return exitOK
		}
		fmt.Fprintf(stderr, "ai-runner plan: %v\n", err)
		printPlanUsage(stderr)
		return exitUsage
	}
	workspaceRoot, err := resolveWorkspace(options.Workspace)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner plan: %v\n", err)
		return exitUsage
	}
	cfg, err := config.Load(options.ConfigPath, nil)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner plan: %v\n", err)
		return exitUsage
	}
	if err := config.Validate(cfg); err != nil {
		fmt.Fprintf(stderr, "ai-runner plan: %v\n", err)
		return exitUsage
	}
	repoRoot, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner plan: resolve repository root: %v\n", err)
		return exitUsage
	}
	service, source, err := buildPlanDependencies(cfg, workspaceRoot, repoRoot)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner plan: %v\n", err)
		return exitUsage
	}
	ref := plan.Ref{Sprint: options.Sprint, Statement: options.Statement}
	state, err := service.State(ctx, ref)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner plan: %v\n", err)
		return exitUsage
	}
	if err := validatePlanFlags(state, options); err != nil {
		fmt.Fprintf(stderr, "ai-runner plan: %v\n", err)
		return exitUsage
	}
	if state.State == plan.StateReadyToRun {
		writePlanOutcome(stdout, plan.Outcome{
			Ref:       ref,
			State:     state.State,
			PlanPath:  state.PlanPath,
			SessionID: state.SessionID,
			TaskIDs:   state.TaskIDs,
			Reason:    state.Reason,
		})
		return exitOK
	}
	command, err := planCommandForOptions(ctx, source, workspaceRoot, options, state)
	if err != nil {
		fmt.Fprintf(stderr, "ai-runner plan: %v\n", err)
		return exitUsage
	}
	outcome, advanceErr := service.Advance(ctx, command)
	writePlanOutcome(stdout, outcome)
	if advanceErr != nil {
		fmt.Fprintf(stderr, "ai-runner plan: %v\n", advanceErr)
		if errors.Is(advanceErr, plan.ErrBlocked) {
			return exitIncomplete
		}
		return exitUsage
	}
	return planOutcomeCode(stderr, outcome)
}

func validatePlanFlags(state plan.PlanState, options planOptions) error {
	switch state.State {
	case plan.StateNew, plan.StateDrafting, plan.StateBlocked:
		if options.Approve || options.PromptSet || options.FeedbackPath != "" {
			return fmt.Errorf("plan %s/%s is in state %s, flags are not allowed",
				options.Sprint, options.Statement, state.State)
		}
	case plan.StateAwaitingFeedback:
		return nil
	case plan.StateSlicing, plan.StateReadyToRun:
		if options.PromptSet || options.FeedbackPath != "" {
			return fmt.Errorf("plan %s/%s is in state %s, --feedback and --prompt are not allowed",
				options.Sprint, options.Statement, state.State)
		}
	default:
		return fmt.Errorf("plan %s/%s is in state %s", options.Sprint, options.Statement, state.State)
	}
	return nil
}

func planCommandForOptions(ctx context.Context, source *store.FilePlanSource, workspaceRoot string, options planOptions, state plan.PlanState) (plan.Command, error) {
	switch state.State {
	case plan.StateNew, plan.StateDrafting, plan.StateSlicing, plan.StateBlocked:
		return statementCommand(ctx, workspaceRoot, options.Sprint, options.Statement)
	case plan.StateAwaitingFeedback:
		if !options.Approve && !options.PromptSet && options.FeedbackPath == "" {
			return statementCommand(ctx, workspaceRoot, options.Sprint, options.Statement)
		}
		feedback, err := buildFeedback(options)
		if err != nil {
			return plan.Command{}, err
		}
		if err := feedback.Validate(state.Ref, state.Questions); err != nil {
			return plan.Command{}, err
		}
		path, err := source.WriteFeedback(ctx, feedback)
		if err != nil {
			return plan.Command{}, err
		}
		return plan.Command{
			Kind:      plan.CommandFeedback,
			Sprint:    options.Sprint,
			Statement: options.Statement,
			Feedback:  &feedback,
			Path:      path,
			CommandID: "feedback:" + string(options.Sprint) + "/" + string(options.Statement) + "/" + feedback.ID,
		}, nil
	default:
		return plan.Command{}, fmt.Errorf("plan %s/%s is in state %s, no command applies",
			options.Sprint, options.Statement, state.State)
	}
}

func statementCommand(ctx context.Context, workspaceRoot string, sprint model.SprintID, statement model.TaskID) (plan.Command, error) {
	source, err := store.NewFileTaskSource(workspaceRoot)
	if err != nil {
		return plan.Command{}, err
	}
	statements, err := source.Statements(ctx, sprint)
	if err != nil {
		return plan.Command{}, err
	}
	for _, current := range statements {
		if current.ID == string(statement) {
			return plan.Command{
				Kind:      plan.CommandStatement,
				Sprint:    sprint,
				Statement: statement,
				Path:      current.Path,
				CommandID: "statement:" + string(sprint) + "/" + string(statement),
			}, nil
		}
	}
	return plan.Command{}, fmt.Errorf("statement %s/%s not found in workspace", sprint, statement)
}

func buildFeedback(options planOptions) (plan.Feedback, error) {
	if options.FeedbackPath != "" {
		path := options.FeedbackPath
		if !filepath.IsAbs(path) {
			root, err := os.Getwd()
			if err != nil {
				return plan.Feedback{}, fmt.Errorf("resolve feedback path: %w", err)
			}
			path = filepath.Join(root, path)
		}
		feedback, err := readFeedbackFile(path, options.Sprint, options.Statement)
		if err != nil {
			return plan.Feedback{}, err
		}
		if feedback.Sprint == "" {
			feedback.Sprint = options.Sprint
		}
		if feedback.Statement == "" {
			feedback.Statement = options.Statement
		}
		return feedback, nil
	}
	return plan.Feedback{
		ID:        cliFeedbackID(options.Sprint, options.Statement, options.Prompt, options.Approve),
		Sprint:    options.Sprint,
		Statement: options.Statement,
		Prompt:    options.Prompt,
		Approved:  options.Approve,
	}, nil
}

func readFeedbackFile(path string, sprint model.SprintID, statement model.TaskID) (plan.Feedback, error) {
	info, err := os.Stat(path)
	if err != nil {
		return plan.Feedback{}, fmt.Errorf("read feedback file %s: %w", path, err)
	}
	if info.IsDir() {
		return plan.Feedback{}, fmt.Errorf("feedback path %s is a directory", path)
	}
	if info.Size() > maxFeedbackFileBytes {
		return plan.Feedback{}, fmt.Errorf("feedback file %s exceeds %d bytes", path, maxFeedbackFileBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return plan.Feedback{}, fmt.Errorf("read feedback file %s: %w", path, err)
	}
	if strings.ContainsRune(string(data), '\x00') {
		return plan.Feedback{}, fmt.Errorf("feedback file %s contains a null byte", path)
	}
	var feedback plan.Feedback
	if err := json.Unmarshal(data, &feedback); err != nil {
		return plan.Feedback{}, fmt.Errorf("parse feedback file %s: %w", path, err)
	}
	if strings.TrimSpace(feedback.ID) == "" {
		return plan.Feedback{}, fmt.Errorf("feedback file %s has no feedback_id", path)
	}
	if feedback.Sprint != "" && feedback.Sprint != sprint {
		return plan.Feedback{}, fmt.Errorf("feedback file %s belongs to sprint %s", path, feedback.Sprint)
	}
	if feedback.Statement != "" && feedback.Statement != statement {
		return plan.Feedback{}, fmt.Errorf("feedback file %s belongs to statement %s", path, feedback.Statement)
	}
	return feedback, nil
}

func cliFeedbackID(sprint model.SprintID, statement model.TaskID, prompt string, approved bool) string {
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s/%s/%t/%s", sprint, statement, approved, prompt)))
	return "cli-" + hex.EncodeToString(digest[:8])
}

func planOutcomeCode(stderr io.Writer, outcome plan.Outcome) int {
	switch outcome.State {
	case plan.StateAwaitingFeedback:
		return exitAwaitingApproval
	case plan.StateReadyToRun:
		return exitOK
	case plan.StateBlocked:
		if strings.TrimSpace(outcome.Reason) != "" {
			fmt.Fprintf(stderr, "ai-runner plan: blocked: %s\n", outcome.Reason)
		} else {
			fmt.Fprintln(stderr, "ai-runner plan: blocked")
		}
		return exitIncomplete
	default:
		fmt.Fprintf(stderr, "ai-runner plan: step did not complete, plan state %s\n", outcome.State)
		return exitUsage
	}
}

func writePlanOutcome(stdout io.Writer, outcome plan.Outcome) {
	if outcome.Ref.Sprint == "" {
		return
	}
	fmt.Fprintf(stdout, "plan: sprint=%s statement=%s state=%s\n", outcome.Ref.Sprint, outcome.Ref.Statement, outcome.State)
	switch outcome.State {
	case plan.StateAwaitingFeedback:
		fmt.Fprintf(stdout, "plan_path: %s\n", outcome.PlanPath)
		fmt.Fprintf(stdout, "session_id: %s\n", outcome.SessionID)
		fmt.Fprintf(stdout, "questions: %d\n", len(outcome.Questions))
		for _, question := range outcome.Questions {
			fmt.Fprintf(stdout, "  - %s: %s\n", question.ID, question.Text)
			if len(question.Options) > 0 {
				fmt.Fprintf(stdout, "    options: %s\n", strings.Join(question.Options, ", "))
			}
		}
	case plan.StateReadyToRun:
		fmt.Fprintf(stdout, "plan_path: %s\n", outcome.PlanPath)
		fmt.Fprintf(stdout, "task_ids: %s\n", formatTaskIDs(outcome.TaskIDs))
	}
	if outcome.Reason != "" {
		fmt.Fprintf(stdout, "reason: %s\n", outcome.Reason)
	}
}
