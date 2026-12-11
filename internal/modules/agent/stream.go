package agent

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/aiforge/aiforge/internal/modules/ai_capability"
)

// Streaming agent runs (P-205).
//
// What is streamed is PROGRESS, not the model's thinking: which phase the loop
// is in, which tool it is about to call, whether that call finished, whether it
// parked for approval, and finally the answer. The loop itself is untouched —
// executor.go grew emit calls, not logic — so a run watched over SSE and a run
// dispatched to the background execute identically and leave the same trace.

// Phases reported by a streaming run, shared with the generative stream so one
// client parser reads both.
const (
	PhaseCallingTool = "calling_tool"
	PhaseGenerating  = "generating"
)

// RunEmitter receives a streaming run's progress. Implemented by the HTTP layer
// over SSE.
//
// Every method returns nothing: an emit failure must never change what the run
// does. A consumer that hung up is a consumer that hung up — the run still owes
// the platform a complete trace and, if a write tool already fired, a completed
// side effect.
type RunEmitter interface {
	State(phase string)
	ToolCall(tool string)
	ToolResult(tool string, isError bool, durationMs int64)
	ApprovalRequired(runID, stepID uuid.UUID, tool string, args map[string]any)
	Delta(text string)
}

// emitter is the nil-safe wrapper the executor holds, so every emit site is one
// unguarded call rather than an `if em != nil` the next edit can forget.
type emitter struct{ out RunEmitter }

func (e *emitter) state(phase string) {
	if e != nil && e.out != nil {
		e.out.State(phase)
	}
}

func (e *emitter) toolCall(tool string) {
	if e != nil && e.out != nil {
		e.out.ToolCall(tool)
	}
}

func (e *emitter) toolResult(tool string, isError bool, durationMs int64) {
	if e != nil && e.out != nil {
		e.out.ToolResult(tool, isError, durationMs)
	}
}

func (e *emitter) approvalRequired(runID, stepID uuid.UUID, tool string, args map[string]any) {
	if e != nil && e.out != nil {
		e.out.ApprovalRequired(runID, stepID, tool, args)
	}
}

func (e *emitter) delta(text string) {
	if e != nil && e.out != nil && text != "" {
		e.out.Delta(text)
	}
}

// TriggerStream creates a run and drives the loop INLINE, emitting progress as
// it goes, then returns the finished (or parked) run.
//
// It executes on a context detached from the caller's, deliberately. A client
// that closes the stream half way through must not cancel the run: the trace is
// run state and a run with a hole in it is not auditable, and a
// reversible_write tool that already fired cannot be un-fired by dropping the
// connection. The stream is a window onto the run, never its lifeline. What a
// disconnect does cost is the answer — the caller must poll GET /agent-runs/{id}
// to collect it.
func (s *Service) TriggerStream(ctx context.Context, in TriggerInput, out RunEmitter) (*Run, error) {
	run, cfg, err := s.createRun(ctx, in)
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(cfg.MaxWallTimeSeconds)*time.Second + 30*time.Second
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	if err := s.execute(bg, run.ID, &emitter{out: out}); err != nil {
		// The failure is recorded on the run row; return the row so the caller
		// streams a terminal state and the trace, not just an error string.
		s.log.Warn("agent: streamed run failed", "run_id", run.ID, "err", err)
	}
	return s.repo.GetRun(bg, run.ID)
}

// primaryText renders a finalized result as the one text delta a stream client
// receives. A single declared string output is sent as itself — the chat shape;
// anything else is sent as compact JSON so a structured result is never silently
// reduced to one of its fields.
func primaryText(cap *ai_capability.Capability, outputs map[string]any) string {
	if len(outputs) == 0 {
		return ""
	}
	if key := ai_capability.PrimaryOutputField(cap.OutputSchema); key != "" {
		if s, ok := outputs[key].(string); ok {
			return s
		}
	}
	if len(outputs) == 1 {
		for _, v := range outputs {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return compactJSON(outputs)
}
