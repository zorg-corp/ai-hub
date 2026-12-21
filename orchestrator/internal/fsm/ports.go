package fsm

import (
	"context"

	"github.com/zorg-corp/ai-hub/orchestrator/internal/model"
)

type EventSink interface {
	Emit(ctx context.Context, event model.Event) error
}
