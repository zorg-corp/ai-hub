package worker_test

import (
	"errors"
	"testing"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
	"github.com/zorg-corp/ai-hub/orchestrator/internal/worker"
)

func TestParseStepResultMarkers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		stdout     string
		wantErr    error
		wantTask   model.TaskID
		wantRole   model.Role
		wantStatus model.Status
	}{
		{
			name:       "plain marker object",
			stdout:     `EXEC_STEP_RESULT {"sprint":"sprint-01","task":"0006","role":"coder","status":"review","verdict":null,"ok":true}`,
			wantTask:   "0006",
			wantRole:   model.RoleCoder,
			wantStatus: model.StatusReview,
		},
		{
			name:       "last marker wins",
			stdout:     "EXEC_STEP_RESULT {\"task\":\"0001\",\"status\":\"in_progress\"}\nnoise\nEXEC_STEP_RESULT {\"task\":\"0006\",\"status\":\"review\"}",
			wantTask:   "0006",
			wantStatus: model.StatusReview,
		},
		{
			name:       "marker inside json envelope string",
			stdout:     `{"type":"result","result":"EXEC_STEP_RESULT {\"task\":\"0006\",\"role\":\"tester\",\"status\":\"review\"}"}`,
			wantTask:   "0006",
			wantRole:   model.RoleTester,
			wantStatus: model.StatusReview,
		},
		{
			name:       "marker inside json envelope object",
			stdout:     `{"type":"result","result":{"sprint":"sprint-01","task":"0006","role":"reviewer","status":"done","ok":true}}`,
			wantTask:   "0006",
			wantRole:   model.RoleReviewer,
			wantStatus: model.StatusDone,
		},
		{
			name:       "json string payload",
			stdout:     `EXEC_STEP_RESULT "{\"task\":\"0006\",\"status\":\"blocked\"}"`,
			wantTask:   "0006",
			wantStatus: model.StatusBlocked,
		},
		{
			name:    "missing marker",
			stdout:  "claude finished without a marker",
			wantErr: worker.ErrMissingResult,
		},
		{
			name:    "empty output",
			stdout:  "  \n\t",
			wantErr: worker.ErrMissingResult,
		},
		{
			name:    "envelope without marker",
			stdout:  `{"type":"result","result":"nothing useful"}`,
			wantErr: worker.ErrMissingResult,
		},
		{
			name:    "corrupted json payload",
			stdout:  `EXEC_STEP_RESULT {"task":"0006","status":`,
			wantErr: worker.ErrCorruptResult,
		},
		{
			name:    "marker without payload",
			stdout:  "EXEC_STEP_RESULT",
			wantErr: worker.ErrCorruptResult,
		},
		{
			name:    "payload without task",
			stdout:  `EXEC_STEP_RESULT {"status":"review"}`,
			wantErr: worker.ErrCorruptResult,
		},
		{
			name:    "payload without status",
			stdout:  `EXEC_STEP_RESULT {"task":"0006"}`,
			wantErr: worker.ErrCorruptResult,
		},
		{
			name:    "scalar payload",
			stdout:  `EXEC_STEP_RESULT 42`,
			wantErr: worker.ErrCorruptResult,
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			step, err := worker.ParseStepResult([]byte(tc.stdout))
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if step.TaskID != tc.wantTask {
				t.Fatalf("task = %q, want %q", step.TaskID, tc.wantTask)
			}
			if step.Role != tc.wantRole {
				t.Fatalf("role = %q, want %q", step.Role, tc.wantRole)
			}
			if step.Status != tc.wantStatus {
				t.Fatalf("status = %q, want %q", step.Status, tc.wantStatus)
			}
		})
	}
}
