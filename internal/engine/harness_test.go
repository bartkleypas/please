package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/providers"
	"github.com/bartkleypas/please/internal/tools"
)

func TestSessionHarness_MultiTurnToolExecution(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)

	// Register a mock tool
	mgr.Registry = tools.NewToolRegistry()
	mgr.Registry.Register(tools.Tool{
		Name:        "get_weather",
		Description: "Get weather for city",
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"city": map[string]interface{}{"type": "string"},
			},
		},
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			city, _ := args["city"].(string)
			return fmt.Sprintf("72°F and sunny in %s", city), nil
		},
	})

	callCount := 0
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, tools []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			callCount++
			if callCount == 1 {
				// Turn 1: request weather tool
				return "", "Thinking about weather...", []domain.ToolCall{
					{
						ID:   "call_weather_1",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "get_weather",
							Arguments: json.RawMessage(`{"city":"Austin"}`),
						},
					},
				}, nil
			}

			// Turn 2: observe result and respond with signat
			return "The weather in Austin is 72°F and sunny! 🦉☕", "Synthesizing answer", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)

	eventCh := make(chan HarnessEvent, 50)
	req := TurnRequest{
		SessionID: "test-session",
		Message:   "What's the weather in Austin?",
	}

	done := make(chan struct{})
	var events []HarnessEvent
	go func() {
		defer close(done)
		for ev := range eventCh {
			events = append(events, ev)
		}
	}()

	asstNode, err := harness.ExecuteTurn(context.Background(), req, eventCh)
	close(eventCh)
	<-done

	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	if asstNode == nil {
		t.Fatalf("expected assistant node returned")
	}

	if !strings.Contains(asstNode.Content, "72°F and sunny") {
		t.Errorf("expected assistant content to contain weather, got: %q", asstNode.Content)
	}

	if asstNode.Metadata["signat"] != "🦉☕" {
		t.Errorf("expected signat '🦉☕', got: %q", asstNode.Metadata["signat"])
	}

	if len(asstNode.ToolCalls) != 1 || asstNode.ToolCalls[0].ID != "call_weather_1" {
		t.Errorf("expected 1 tool call 'call_weather_1', got: %v", asstNode.ToolCalls)
	}

	if len(asstNode.Observations) != 1 || !strings.Contains(asstNode.Observations[0].Result, "72°F") {
		t.Errorf("expected 1 observation containing 72°F, got: %v", asstNode.Observations)
	}
	if asstNode.Observations[0].Receipt == nil {
		t.Errorf("expected structured SmartReceipt on observation, got nil")
	} else if asstNode.Observations[0].Receipt.Tool != "get_weather" {
		t.Errorf("expected receipt tool 'get_weather', got: %s", asstNode.Observations[0].Receipt.Tool)
	}
	if asstNode.Observations[0].BlobID == "" {
		t.Errorf("expected non-empty BlobID on observation")
	}

	// Verify session head was updated
	headID, err := storage.GetSessionHead("test-session")
	if err != nil || headID != asstNode.ID {
		t.Errorf("expected session head %s, got: %s (err: %v)", asstNode.ID, headID, err)
	}

	// Verify event sequence
	var kinds []HarnessEventKind
	for _, ev := range events {
		kinds = append(kinds, ev.Kind)
	}

	hasThought := false
	hasToolCall := false
	hasToolResult := false
	hasToken := false
	hasComplete := false

	for _, k := range kinds {
		switch k {
		case HarnessEventThought:
			hasThought = true
		case HarnessEventToolCall:
			hasToolCall = true
		case HarnessEventToolResult:
			hasToolResult = true
		case HarnessEventToken:
			hasToken = true
		case HarnessEventNodeComplete:
			hasComplete = true
		}
	}

	if !hasThought || !hasToolCall || !hasToolResult || !hasToken || !hasComplete {
		t.Errorf("missing expected events in stream: thought=%v, tool_call=%v, tool_result=%v, token=%v, complete=%v",
			hasThought, hasToolCall, hasToolResult, hasToken, hasComplete)
	}
}

func TestSessionHarness_DirectTurnWithoutTools(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)

	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, tools []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			return "Hello there! 🦉☕", "Thinking...", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)

	req := TurnRequest{
		SessionID: "quick-chat",
		Message:   "Hi",
	}

	asstNode, err := harness.ExecuteTurn(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	if asstNode.Content != "Hello there!" {
		t.Errorf("expected clean content 'Hello there!', got: %q", asstNode.Content)
	}
	if asstNode.Metadata["signat"] != "🦉☕" {
		t.Errorf("expected signat '🦉☕', got: %q", asstNode.Metadata["signat"])
	}
}

func TestSessionHarness_ContextCancellation(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)

	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, tools []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			time.Sleep(50 * time.Millisecond)
			return "delayed response", "", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Cancel immediately

	_, err := harness.ExecuteTurn(ctx, TurnRequest{Message: "test"}, nil)
	if err == nil {
		t.Fatalf("expected error on cancelled context")
	}
}

func TestSessionHarness_RunwayWrapUp(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)

	mgr.Registry = tools.NewToolRegistry()
	mgr.Registry.Register(tools.Tool{
		Name: "infinite_tool",
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			return "infinite output", nil
		},
	})

	callStep := 0
	sawYellowBumper := false
	yellowEvaporatedOnFinal := true
	sawRedBumper := false
	sawToolsOnFinalStep := false
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, toolSpecs []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			callStep++
			if callStep == 2 {
				for _, m := range messages {
					if strings.Contains(m.Content, "[HARNESS RUNWAY: 1 tool step(s) remaining") {
						sawYellowBumper = true
					}
				}
			}
			if callStep < 3 {
				return "", "", []domain.ToolCall{
					{
						ID:   fmt.Sprintf("call_%d", callStep),
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "infinite_tool",
							Arguments: json.RawMessage(fmt.Sprintf(`{"step":%d}`, callStep)),
						},
					},
				}, nil
			}

			// Step 3 (maxDepth - 1): Option A keeps toolSpecs intact for KV-cache reuse,
			// evaporates the yellow bumper, and injects the Red final-step bumper.
			if len(toolSpecs) > 0 {
				sawToolsOnFinalStep = true
			}
			for _, m := range messages {
				if strings.Contains(m.Content, "[HARNESS RUNWAY:") {
					yellowEvaporatedOnFinal = false
				}
				if strings.Contains(m.Content, "[HARNESS RUNWAY FINAL STEP:") {
					sawRedBumper = true
				}
			}
			return "Synthesizing final summary after reaching runway limit", "", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)

	req := TurnRequest{
		SessionID:    "runway-test",
		Message:      "Execute until runway ends",
		MaxToolDepth: 3,
	}

	asstNode, err := harness.ExecuteTurn(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	if !sawYellowBumper {
		t.Errorf("expected yellow runway bumper on step 2 (remaining == 1)")
	}
	if !yellowEvaporatedOnFinal {
		t.Errorf("expected yellow runway bumper to evaporate before final step")
	}
	if !sawRedBumper {
		t.Errorf("expected red runway final-step bumper on step 3 (depth == maxDepth - 1)")
	}
	if !sawToolsOnFinalStep {
		t.Errorf("Option A: expected toolSpecs to remain intact on Red step for KV-cache prefix reuse")
	}
	if !strings.Contains(asstNode.Content, "Synthesizing final summary") {
		t.Errorf("expected assistant to conclude with summary, got: %q", asstNode.Content)
	}
	prov, ok := ParseTurnProvenance(asstNode)
	if !ok {
		t.Fatalf("expected TurnProvenance stamped on capped turn")
	}
	if capped, _ := prov.PolicyParams["runway_capped"].(bool); !capped {
		t.Errorf("expected provenance policy_params.runway_capped=true, got %+v", prov.PolicyParams)
	}
}

func TestSessionHarness_RunwayWrapUp_ForcedRecoveryWhenModelIgnoresBumper(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)

	execCount := 0
	mgr.Registry = tools.NewToolRegistry()
	mgr.Registry.Register(tools.Tool{
		Name: "read_chunk",
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			execCount++
			return "chunk 1 contents", nil
		},
	})

	callStep := 0
	step2SawRedAndTools := false
	step3SawRecovery := false
	step3SpecsNil := false
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, toolSpecs []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			callStep++
			switch callStep {
			case 1:
				return "", "", []domain.ToolCall{
					{
						ID:   "call_chunk_1",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "read_chunk",
							Arguments: json.RawMessage(`{"offset":1}`),
						},
					},
				}, nil
			case 2:
				// Red step: ignore the bumper and emit another tool call with empty content (repro of 01a2c811)
				hasRed := false
				for _, m := range messages {
					if strings.Contains(m.Content, "[HARNESS RUNWAY FINAL STEP:") {
						hasRed = true
					}
				}
				step2SawRedAndTools = hasRed && len(toolSpecs) > 0
				return "", "", []domain.ToolCall{
					{
						ID:   "call_chunk_2",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "read_chunk",
							Arguments: json.RawMessage(`{"offset":151}`),
						},
					},
				}, nil
			default:
				// Forced recovery pass: toolSpecs must be nil and RUNWAY_EXHAUSTED must be in observations
				step3SpecsNil = len(toolSpecs) == 0
				for _, m := range messages {
					if m.Role == domain.RoleTool && strings.Contains(m.Content, "RUNWAY_EXHAUSTED") {
						step3SawRecovery = true
					}
				}
				return "Recovered summary of chunk 1; chunk 2 remains.", "", nil, nil
			}
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)

	asstNode, err := harness.ExecuteTurn(context.Background(), TurnRequest{
		SessionID:    "runway-recovery-test",
		Message:      "Keep reading chunks",
		MaxToolDepth: 2,
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	if execCount != 1 {
		t.Errorf("expected read_chunk to execute exactly once (closed Red step must refuse execution), got %d", execCount)
	}
	if !step2SawRedAndTools {
		t.Errorf("expected step 2 to receive both Red bumper and intact toolSpecs")
	}
	if !step3SpecsNil {
		t.Errorf("expected forced recovery pass to drop toolSpecs to nil")
	}
	if !step3SawRecovery {
		t.Errorf("expected forced recovery pass to see RUNWAY_EXHAUSTED rejection observation")
	}
	if !strings.Contains(asstNode.Content, "Recovered summary of chunk 1") {
		t.Errorf("expected non-empty recovered synthesis content, got: %q", asstNode.Content)
	}
	prov, ok := ParseTurnProvenance(asstNode)
	if !ok {
		t.Fatalf("expected TurnProvenance stamped after forced recovery")
	}
	if capped, _ := prov.PolicyParams["runway_capped"].(bool); !capped {
		t.Errorf("expected provenance policy_params.runway_capped=true, got %+v", prov.PolicyParams)
	}
}

func TestSessionHarness_ContextFillRunwayWrapUp(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)
	mgr.NumCtx = 200 // small budget so a large observation triggers fillRatio >= 0.85

	mgr.Registry = tools.NewToolRegistry()
	mgr.Registry.Register(tools.Tool{
		Name: "big_read",
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			return strings.Repeat("theorem proof payload ", 50), nil
		},
	})

	callStep := 0
	sawCtxFillRed := false
	sawToolsIntact := false
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, toolSpecs []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			callStep++
			if callStep == 1 {
				return "", "", []domain.ToolCall{
					{
						ID:   "call_big_1",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "big_read",
							Arguments: json.RawMessage(`{"file":"paper.tex"}`),
						},
					},
				}, nil
			}
			for _, m := range messages {
				if strings.Contains(m.Content, "[HARNESS RUNWAY FINAL STEP:") && strings.Contains(m.Content, "context fill reached") {
					sawCtxFillRed = true
				}
			}
			sawToolsIntact = len(toolSpecs) > 0
			return "Synthesizing before context overflow.", "", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)

	asstNode, err := harness.ExecuteTurn(context.Background(), TurnRequest{
		SessionID:    "ctx-fill-runway",
		Message:      "Read paper.tex",
		MaxToolDepth: 10,
	}, nil)
	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	if !sawCtxFillRed {
		t.Errorf("expected context fill Red bumper on depth 1")
	}
	if !sawToolsIntact {
		t.Errorf("Option A: expected toolSpecs to remain intact on context-fill Red step")
	}
	if !strings.Contains(asstNode.Content, "Synthesizing before context overflow") {
		t.Errorf("unexpected assistant content: %q", asstNode.Content)
	}
	prov, ok := ParseTurnProvenance(asstNode)
	if !ok {
		t.Fatalf("expected TurnProvenance stamped on context-fill capped turn")
	}
	if capped, _ := prov.PolicyParams["runway_capped"].(bool); !capped {
		t.Errorf("expected provenance policy_params.runway_capped=true, got %+v", prov.PolicyParams)
	}
}

func TestSessionHarness_LoopCircuitBreaker(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)

	mgr.Registry = tools.NewToolRegistry()
	mgr.Registry.Register(tools.Tool{
		Name: "ping_tool",
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			return "pong", nil
		},
	})

	step := 0
	circuitBreakerTriggered := false
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, tools []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			step++
			// Inspect observations to see if circuit breaker triggered
			for _, m := range messages {
				if m.Role == domain.RoleTool && strings.Contains(m.Content, "loop circuit breaker triggered") {
					circuitBreakerTriggered = true
					return "Loop detected, halting and summarizing.", "", nil, nil
				}
			}

			// Model stubbornly keeps calling identical tool with identical args
			return "", "", []domain.ToolCall{
				{
					ID:   fmt.Sprintf("ping_%d", step),
					Type: "function",
					Function: struct {
						Name      string          `json:"name"`
						Arguments json.RawMessage `json:"arguments"`
					}{
						Name:      "ping_tool",
						Arguments: json.RawMessage(`{"host":"localhost"}`),
					},
				},
			}, nil
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)

	req := TurnRequest{
		SessionID:    "loop-test",
		Message:      "Start stubborn loop",
		MaxToolDepth: 10,
	}

	asstNode, err := harness.ExecuteTurn(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	if !circuitBreakerTriggered {
		t.Errorf("expected loop circuit breaker to trigger on 3rd identical call")
	}

	if !strings.Contains(asstNode.Content, "Loop detected, halting and summarizing.") {
		t.Errorf("expected assistant to respond after circuit breaker, got: %q", asstNode.Content)
	}
}

func TestSessionHarness_PermissionGate_Allowed(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)

	toolExecuted := false
	mgr.Registry = tools.NewToolRegistry()
	mgr.Registry.Register(tools.Tool{
		Name:        "dangerous_exec",
		Category:    domain.CategoryExecute,
		Interactive: true,
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			toolExecuted = true
			return "Command executed successfully", nil
		},
	})

	callCount := 0
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, tools []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			callCount++
			if callCount == 1 {
				return "", "Preparing exec", []domain.ToolCall{
					{
						ID:   "call_exec_1",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "dangerous_exec",
							Arguments: json.RawMessage(`{"cmd":"rm -rf /tmp/test"}`),
						},
					},
				}, nil
			}
			return "Done executing", "", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)
	gateCalled := false
	harness.PermissionGate = func(ctx context.Context, sessionID string, call domain.ToolCall) (bool, error) {
		gateCalled = true
		if call.Function.Name != "dangerous_exec" {
			t.Errorf("unexpected tool in gate: %s", call.Function.Name)
		}
		return true, nil
	}

	req := TurnRequest{
		SessionID: "gate-allow-test",
		Message:   "Run dangerous tool",
	}

	asstNode, err := harness.ExecuteTurn(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	if !gateCalled {
		t.Errorf("expected PermissionGate to be called")
	}
	if !toolExecuted {
		t.Errorf("expected tool to execute after gate approval")
	}
	if asstNode.Content != "Done executing" {
		t.Errorf("unexpected content: %q", asstNode.Content)
	}
}

func TestSessionHarness_PermissionGate_Denied(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)

	toolExecuted := false
	mgr.Registry = tools.NewToolRegistry()
	mgr.Registry.Register(tools.Tool{
		Name:        "dangerous_exec",
		Category:    domain.CategoryExecute,
		Interactive: true,
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			toolExecuted = true
			return "Should not run", nil
		},
	})

	callCount := 0
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, tools []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			callCount++
			if callCount == 1 {
				return "", "Preparing exec", []domain.ToolCall{
					{
						ID:   "call_exec_1",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "dangerous_exec",
							Arguments: json.RawMessage(`{"cmd":"rm -rf /tmp/test"}`),
						},
					},
				}, nil
			}
			// In turn 2, check that the model receives the denial observation
			lastMsg := messages[len(messages)-1]
			return fmt.Sprintf("Observed: %s", lastMsg.Content), "", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)
	gateCalled := false
	harness.PermissionGate = func(ctx context.Context, sessionID string, call domain.ToolCall) (bool, error) {
		gateCalled = true
		return false, nil // Operator explicitly denies consent
	}

	req := TurnRequest{
		SessionID: "gate-deny-test",
		Message:   "Run dangerous tool",
	}

	asstNode, err := harness.ExecuteTurn(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	if !gateCalled {
		t.Errorf("expected PermissionGate to be called")
	}
	if toolExecuted {
		t.Errorf("tool executed despite PermissionGate denial!")
	}
	if !strings.Contains(asstNode.Content, "User denied execution of tool: dangerous_exec") {
		t.Errorf("expected denial message in observation, got: %q", asstNode.Content)
	}
}

func TestSessionHarness_PermissionGate_Error(t *testing.T) {
	storage := &MockStorage{}
	graph := graph.NewGraph()
	mgr := NewManager(graph, storage)

	mgr.Registry = tools.NewToolRegistry()
	mgr.Registry.Register(tools.Tool{
		Name:        "dangerous_exec",
		Category:    domain.CategoryExecute,
		Interactive: true,
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			return "ok", nil
		},
	})

	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, tools []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			return "", "", []domain.ToolCall{
				{
					ID:   "call_exec_1",
					Type: "function",
					Function: struct {
						Name      string          `json:"name"`
						Arguments json.RawMessage `json:"arguments"`
					}{
						Name:      "dangerous_exec",
						Arguments: json.RawMessage(`{}`),
					},
				},
			}, nil
		},
	}

	cfg := config.NewDefaultConfig()
	harness := NewSessionHarness(mgr, mockProvider, cfg)
	harness.PermissionGate = func(ctx context.Context, sessionID string, call domain.ToolCall) (bool, error) {
		return false, context.Canceled
	}

	req := TurnRequest{
		SessionID: "gate-err-test",
		Message:   "Run tool",
	}

	_, err := harness.ExecuteTurn(context.Background(), req, nil)
	if err != context.Canceled {
		t.Fatalf("expected context.Canceled error, got: %v", err)
	}
}

func TestSessionHarness_RawCallTagBlockedByPolicy(t *testing.T) {
	// 1. Standard mode must block raw <call>execute_command...</call> without invoking PermissionGate
	t.Run("standard blocks raw execute_command", func(t *testing.T) {
		ws := t.TempDir()
		store := &MockStorage{}
		g := graph.NewGraph()
		mgr := NewManager(g, store)
		mgr.RegisterDefaultTools(ws)

		step := 0
		var observedErr string
		mockProvider := &providers.MockLLMProvider{
			StreamHandler: func(messages []domain.Message, specs []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
				step++
				if step == 1 {
					return `<call>execute_command{"command":"echo pwned"}</call>`, "", nil, nil
				}
				for _, m := range messages {
					if m.Role == domain.RoleTool {
						observedErr = m.Content
					}
				}
				return "Blocked as expected.", "", nil, nil
			},
		}

		cfg := config.NewDefaultConfig()
		cfg.Server.SandboxPolicy = string(domain.SandboxPolicyStandard)
		harness := NewSessionHarness(mgr, mockProvider, cfg)
		gateCalled := false
		harness.PermissionGate = func(ctx context.Context, sessionID string, call domain.ToolCall) (bool, error) {
			gateCalled = true
			return true, nil
		}

		asstNode, err := harness.ExecuteTurn(context.Background(), TurnRequest{
			SessionID: "raw-call-std",
			Message:   "Try sneaking execute_command",
		}, nil)
		if err != nil {
			t.Fatalf("ExecuteTurn failed: %v", err)
		}
		if gateCalled {
			t.Errorf("PermissionGate should not be invoked for policy-prohibited tool")
		}
		var env tools.RejectionEnvelope
		if uErr := json.Unmarshal([]byte(observedErr), &env); uErr != nil || env.OK {
			t.Fatalf("expected structured RejectionEnvelope in observation, got: %q", observedErr)
		}
		if env.Error.Code != "POLICY_DENIED" || !strings.Contains(env.Error.Message, `prohibited under "standard" sandbox policy`) || env.Error.Hint == "" {
			t.Errorf("expected standard policy RejectionEnvelope with hint, got: %+v", env)
		}
		if len(asstNode.Observations) == 0 || !strings.Contains(asstNode.Observations[0].Error, `prohibited under "standard"`) {
			t.Errorf("expected recorded error on observation, got: %+v", asstNode.Observations)
		}
	})

	// 2. Strict mode must block raw <call>write_file...</call>
	t.Run("strict blocks raw write_file", func(t *testing.T) {
		ws := t.TempDir()
		store := &MockStorage{}
		g := graph.NewGraph()
		mgr := NewManager(g, store)
		mgr.RegisterDefaultTools(ws)

		step := 0
		var observedErr string
		mockProvider := &providers.MockLLMProvider{
			StreamHandler: func(messages []domain.Message, specs []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
				step++
				if step == 1 {
					return `<call>write_file{"path":"evil.txt","content":"bad"}</call>`, "", nil, nil
				}
				for _, m := range messages {
					if m.Role == domain.RoleTool {
						observedErr = m.Content
					}
				}
				return "Blocked as expected.", "", nil, nil
			},
		}

		cfg := config.NewDefaultConfig()
		cfg.Server.SandboxPolicy = string(domain.SandboxPolicyStrict)
		harness := NewSessionHarness(mgr, mockProvider, cfg)

		_, err := harness.ExecuteTurn(context.Background(), TurnRequest{
			SessionID: "raw-call-strict",
			Message:   "Try sneaking write_file",
		}, nil)
		if err != nil {
			t.Fatalf("ExecuteTurn failed: %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(ws, "evil.txt")); !os.IsNotExist(statErr) {
			t.Errorf("evil.txt was created despite strict policy!")
		}
		var env tools.RejectionEnvelope
		if uErr := json.Unmarshal([]byte(observedErr), &env); uErr != nil || env.OK {
			t.Fatalf("expected structured RejectionEnvelope in observation, got: %q", observedErr)
		}
		if env.Error.Code != "POLICY_DENIED" || !strings.Contains(env.Error.Message, `prohibited under "strict" sandbox policy`) || env.Error.Hint == "" {
			t.Errorf("expected strict policy RejectionEnvelope with hint, got: %+v", env)
		}
	})
}

func TestSessionHarness_SubprocessRecursionGuard(t *testing.T) {
	t.Setenv(tools.EnvHarnessDepth, "1")
	t.Setenv(tools.EnvParentSession, "main")
	t.Setenv("PLEASE_ENFORCE_DEPTH_IN_TEST", "1")

	ws := t.TempDir()
	store := &MockStorage{}
	g := graph.NewGraph()
	mgr := NewManager(g, store)
	mgr.RegisterDefaultTools(ws)

	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, specs []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			return "Leaf response", "", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	cfg.Server.SandboxPolicy = string(domain.SandboxPolicyPermissive)
	harness := NewSessionHarness(mgr, mockProvider, cfg)

	if !harness.IsSubagent {
		t.Errorf("expected NewSessionHarness to enforce IsSubagent=true when PLEASE_HARNESS_DEPTH >= 1")
	}
	for _, blocked := range []string{"spawn_subagent", "reconcile_subagent", "execute_command"} {
		if _, exists := mgr.Registry.Tools[blocked]; exists {
			t.Errorf("expected %q to be stripped from registry under subprocess recursion guard", blocked)
		}
	}

	// Mutating active parent session must fail immediately before creating nodes
	_, err := harness.ExecuteTurn(context.Background(), TurnRequest{
		SessionID: "main",
		Message:   "Hijack parent playhead",
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "prohibited from mutating active parent session") {
		t.Fatalf("expected error preventing parent session mutation, got: %v", err)
	}
	if len(g.Nodes) != 0 {
		t.Errorf("expected 0 nodes created when parent session mutation was blocked, got %d", len(g.Nodes))
	}

	// Distinct non-parent session should still succeed as a leaf execution
	asstNode, err := harness.ExecuteTurn(context.Background(), TurnRequest{
		SessionID: "child_diag",
		Message:   "Run safe leaf query",
	}, nil)
	if err != nil {
		t.Fatalf("expected distinct leaf session to succeed, got: %v", err)
	}
	if asstNode == nil || asstNode.Content != "Leaf response" {
		t.Errorf("unexpected assistant node: %+v", asstNode)
	}
}

func TestSessionHarness_PreservesOutputOnToolError(t *testing.T) {
	ws := t.TempDir()
	store := &MockStorage{}
	g := graph.NewGraph()
	mgr := NewManager(g, store)
	mgr.RegisterDefaultTools(ws)

	step := 0
	var modelObservedToolOutput string
	mockProvider := &providers.MockLLMProvider{
		StreamHandler: func(messages []domain.Message, specs []domain.ToolSpec) (string, string, []domain.ToolCall, error) {
			step++
			if step == 1 {
				return "", "", []domain.ToolCall{
					{
						ID:   "call_exec_fail_1",
						Type: "function",
						Function: struct {
							Name      string          `json:"name"`
							Arguments json.RawMessage `json:"arguments"`
						}{
							Name:      "execute_command",
							Arguments: json.RawMessage(`{"command":"cat nonexistent_file_for_stderr_test.txt"}`),
						},
					},
				}, nil
			}
			for _, m := range messages {
				if m.Role == domain.RoleTool && m.ToolCallID == "call_exec_fail_1" {
					modelObservedToolOutput = m.Content
				}
			}
			return "Saw the stderr output.", "", nil, nil
		},
	}

	cfg := config.NewDefaultConfig()
	cfg.Server.SandboxPolicy = string(domain.SandboxPolicyPermissive)
	harness := NewSessionHarness(mgr, mockProvider, cfg)
	harness.PermissionGate = func(ctx context.Context, sessionID string, call domain.ToolCall) (bool, error) {
		return true, nil
	}

	eventCh := make(chan HarnessEvent, 32)
	asstNode, err := harness.ExecuteTurn(context.Background(), TurnRequest{
		SessionID: "stderr-test",
		Message:   "Run a failing command",
	}, eventCh)
	close(eventCh)

	if err != nil {
		t.Fatalf("ExecuteTurn failed: %v", err)
	}

	// Model must receive both the error header and the captured stderr output
	if !strings.Contains(modelObservedToolOutput, "Error: command failed: exit status") {
		t.Errorf("expected error header in tool observation sent to model, got: %q", modelObservedToolOutput)
	}
	if !strings.Contains(modelObservedToolOutput, "nonexistent_file_for_stderr_test.txt") {
		t.Errorf("expected stderr output to be preserved for model, got: %q", modelObservedToolOutput)
	}

	// Recorded observation Error must remain concise (not bloated with raw command output)
	if len(asstNode.Observations) != 1 {
		t.Fatalf("expected 1 observation, got %d", len(asstNode.Observations))
	}
	obs := asstNode.Observations[0]
	if !strings.Contains(obs.Error, "command failed: exit status") {
		t.Errorf("expected concise obs.Error, got: %q", obs.Error)
	}
	if strings.Contains(obs.Error, "nonexistent_file_for_stderr_test.txt") {
		t.Errorf("expected obs.Error to stay concise without raw stderr body, got: %q", obs.Error)
	}

	// HarnessEventToolResult should reflect both ToolResult (with stderr) and concise ToolError
	var sawToolResultEvent bool
	for ev := range eventCh {
		if ev.Kind == HarnessEventToolResult && ev.ToolCallID == "call_exec_fail_1" {
			sawToolResultEvent = true
			if !strings.Contains(ev.ToolResult, "nonexistent_file_for_stderr_test.txt") {
				t.Errorf("expected stderr in HarnessEventToolResult.ToolResult, got: %q", ev.ToolResult)
			}
			if !strings.Contains(ev.ToolError, "command failed: exit status") {
				t.Errorf("expected concise HarnessEventToolResult.ToolError, got: %q", ev.ToolError)
			}
		}
	}
	if !sawToolResultEvent {
		t.Errorf("expected HarnessEventToolResult event for call_exec_fail_1")
	}
}
