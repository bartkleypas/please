package engine

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/providers"
	"github.com/bartkleypas/please/internal/storage"
	"github.com/bartkleypas/please/internal/tools"
)

// HarnessEventKind defines the types of events emitted during turn execution.
type HarnessEventKind string

const (
	HarnessEventToken        HarnessEventKind = "token"
	HarnessEventThought      HarnessEventKind = "thought"
	HarnessEventToolCall     HarnessEventKind = "tool_call"
	HarnessEventToolResult   HarnessEventKind = "tool_result"
	HarnessEventNodeComplete HarnessEventKind = "node_complete"
	HarnessEventError        HarnessEventKind = "error"
)

// HarnessEvent represents a single observable event during turn execution.
type HarnessEvent struct {
	Kind HarnessEventKind

	// Chunk for token / thought
	Chunk string

	// For tool_call
	ToolCallID string
	ToolName   string
	ToolArgs   map[string]interface{}

	// For tool_result
	ToolResult string
	ToolError  string

	// For node_complete
	Node *graph.Node

	// For error
	Err error
}

// TurnRequest defines the inputs required to execute an agent turn.
type TurnRequest struct {
	SessionID     string
	UserNodeID    string
	ParentID      string
	Message       string
	Role          string
	Images        []string
	MaxToolDepth  int
	ActiveFile    string
	CursorLine    int
	SelectedLines string
	SelectedCode  string
	Context       map[string]string
}

// PermissionGate is invoked prior to executing an interactive or gated tool call.
// It returns true if the operator approves execution, or false if denied.
// An error indicates cancellation or an unrecoverable gate failure.
type PermissionGate func(ctx context.Context, sessionID string, call domain.ToolCall) (bool, error)

// SessionHarness orchestrates the sequential multi-turn agent lifecycle:
// context assembly, LLM streaming, tool execution, observation recording,
// and DAG state persistence.
type SessionHarness struct {
	Manager        *Manager
	Provider       providers.Provider
	Config         *config.Config
	OnNodeSaved    func(node *graph.Node)
	PermissionGate PermissionGate
	IsSubagent     bool
}

// IsSubprocessRecursion checks whether the current process is executing inside a child
// subprocess spawned by execute_command (PLEASE_HARNESS_DEPTH >= 1) per ADR 023.
// Hermetic unit test binaries (go test) are exempted unless PLEASE_ENFORCE_DEPTH_IN_TEST=1 is set.
func IsSubprocessRecursion() (int, string, bool) {
	rawDepth := strings.TrimSpace(os.Getenv(tools.EnvHarnessDepth))
	if rawDepth == "" {
		return 0, "", false
	}
	depth, err := strconv.Atoi(rawDepth)
	if err != nil || depth < 1 {
		return 0, "", false
	}
	if flag.Lookup("test.v") != nil && os.Getenv("PLEASE_ENFORCE_DEPTH_IN_TEST") != "1" {
		return 0, "", false
	}
	parentSession := strings.TrimSpace(os.Getenv(tools.EnvParentSession))
	return depth, parentSession, true
}

// NewSessionHarness creates an initialized SessionHarness instance.
func NewSessionHarness(mgr *Manager, provider providers.Provider, cfg *config.Config) *SessionHarness {
	h := &SessionHarness{
		Manager:  mgr,
		Provider: provider,
		Config:   cfg,
	}
	if _, _, recursed := IsSubprocessRecursion(); recursed {
		h.IsSubagent = true
		if h.Manager != nil && h.Manager.Registry != nil {
			delete(h.Manager.Registry.Tools, "execute_command")
			delete(h.Manager.Registry.Tools, "spawn_subagent")
			delete(h.Manager.Registry.Tools, "reconcile_subagent")
		}
	}
	h.EnableDelegation()
	return h
}

// NewSubagentHarness creates an initialized SessionHarness instance for an isolated child subagent (ADR 022).
// Child subagents have IsSubagent=true, inherit any supplied PermissionGate (ADR 023), and cannot recursively spawn further subagents.
func NewSubagentHarness(mgr *Manager, provider providers.Provider, cfg *config.Config, gate ...PermissionGate) *SessionHarness {
	var pg PermissionGate
	if len(gate) > 0 {
		pg = gate[0]
	}
	return &SessionHarness{
		Manager:        mgr,
		Provider:       provider,
		Config:         cfg,
		PermissionGate: pg,
		IsSubagent:     true,
	}
}

// EnableDelegation registers the spawn_subagent tool into the harness manager's registry (ADR 022).
// Excluded if this harness is already a child subagent (anti-recursion ceiling = 1).
func (h *SessionHarness) EnableDelegation() {
	if h.IsSubagent || h.Manager == nil || h.Manager.Registry == nil || h.Provider == nil {
		return
	}
	orchestrator := NewSubagentOrchestrator(h.Manager, h.Provider, h.Config)
	orchestrator.ParentHarness = h
	h.Manager.Registry.RegisterDelegation(orchestrator)
}

// ExecuteTurn executes a full multi-turn conversational cycle for a single session.
// It emits events to eventCh (if provided) and returns the final assistant Node upon completion.
func (h *SessionHarness) ExecuteTurn(ctx context.Context, req TurnRequest, eventCh chan<- HarnessEvent) (*graph.Node, error) {
	emit := func(ev HarnessEvent) {
		if eventCh != nil {
			select {
			case eventCh <- ev:
			case <-ctx.Done():
			}
		}
	}

	// 0. Ambient client context setting
	if req.ActiveFile != "" || req.CursorLine > 0 || req.SelectedLines != "" || req.SelectedCode != "" || len(req.Context) > 0 {
		clientCtx := make(map[string]string)
		for k, v := range req.Context {
			clientCtx[k] = v
		}
		if req.ActiveFile != "" {
			clientCtx["active_file"] = req.ActiveFile
		}
		if req.CursorLine > 0 {
			clientCtx["cursor_line"] = fmt.Sprintf("%d", req.CursorLine)
		}
		if req.SelectedLines != "" {
			clientCtx["selected_lines"] = req.SelectedLines
		}
		if req.SelectedCode != "" {
			clientCtx["selected_code"] = req.SelectedCode
		}
		if len(clientCtx) > 0 {
			h.Manager.SetClientContext(clientCtx)
			defer h.Manager.SetClientContext(nil)
		}
	}

	// 1. Resolve existing user node if specified (e.g. pre-created by client)
	var userNode *graph.Node
	if req.UserNodeID != "" {
		if existing, err := h.Manager.GetNode(req.UserNodeID); err == nil && existing != nil {
			userNode = existing
		} else {
			if _, _, syncErr := h.Manager.Sync(); syncErr == nil {
				if syncedNode, err := h.Manager.GetNode(req.UserNodeID); err == nil && syncedNode != nil {
					userNode = syncedNode
				}
			}
		}
	}

	// 2. Resolve parent ID if a new user node must be created
	parentID := req.ParentID
	sessionID := req.SessionID
	if sessionID == "" {
		sessionID = "main"
	}

	if depth, parentSess, recursed := IsSubprocessRecursion(); recursed {
		if parentSess != "" && sessionID == parentSess {
			err := fmt.Errorf("security error: subprocess at PLEASE_HARNESS_DEPTH=%d is prohibited from mutating active parent session %q", depth, parentSess)
			emit(HarnessEvent{Kind: HarnessEventError, Err: err})
			return nil, err
		}
	}

	if userNode == nil && parentID == "" {
		if h.Manager != nil && h.Manager.Storage != nil {
			if headID, err := h.Manager.Storage.GetSessionHead(sessionID); err == nil && headID != "" {
				parentID = headID
			}
		}
		if parentID == "" {
			// If parent_session_id is provided in context (e.g. child subagent turn), resolve the Genesis root of that parent branch
			var parentSessionID string
			if req.Context != nil {
				parentSessionID = req.Context["parent_session_id"]
			}
			if parentSessionID != "" && h.Manager != nil {
				if rootNode, err := h.Manager.GetSessionRoot(parentSessionID); err == nil && rootNode != nil {
					parentID = rootNode.ID
				}
			}
		}
		if parentID == "" {
			if sessionID == "main" || sessionID == "" {
				// Single-session default / interactive TUI: snap to latest playhead
				_, lastID, err := h.Manager.Sync()
				if err == nil && lastID != "" {
					parentID = lastID
				}
			} else {
				// Dedicated named/ACP session: isolate from foreign threads and branch from system root
				if sysRoot, err := h.Manager.GetSystemRoot(); err == nil && sysRoot != nil {
					parentID = sysRoot.ID
				} else {
					// Fallback to latest playhead only if no system root exists
					_, lastID, err := h.Manager.Sync()
					if err == nil && lastID != "" {
						parentID = lastID
					}
				}
			}
		}
	}

	// 3. Create User Node if not already existing
	if userNode == nil {
		role := domain.RoleUser
		if req.Role != "" {
			role = domain.Role(req.Role)
		}

		var err error
		userNode, err = h.Manager.CreateNode(parentID, role, req.Message, false)
		if err != nil {
			emit(HarnessEvent{Kind: HarnessEventError, Err: fmt.Errorf("failed to create node: %w", err)})
			return nil, err
		}

		if len(req.Images) > 0 {
			h.Manager.AttachImages(userNode, req.Images)
			_ = h.Manager.Storage.SaveNode(userNode)
		}

		if len(req.Context) > 0 {
			if userNode.Metadata == nil {
				userNode.Metadata = make(map[string]string)
			}
			for k, v := range req.Context {
				userNode.Metadata[k] = v
			}
			_ = h.Manager.Storage.SaveNode(userNode)
		}

		if h.OnNodeSaved != nil {
			h.OnNodeSaved(userNode)
		}
	}

	maxDepth := req.MaxToolDepth
	if maxDepth <= 0 && h.Config != nil && h.Config.Server != nil {
		maxDepth = h.Config.Server.GetMaxToolDepth()
	}
	if maxDepth <= 0 {
		maxDepth = 15
	}

	var asstNode *graph.Node
	var segments []AssistantSegment
	var stepPayloads []string
	var lastMessages []domain.Message
	var lastToolSpecs []domain.ToolSpec
	invokedToolArgs := make(map[string]int)

	// Multi-turn tool execution loop
	for depth := 0; depth < maxDepth; depth++ {
		select {
		case <-ctx.Done():
			emit(HarnessEvent{Kind: HarnessEventError, Err: ctx.Err()})
			return asstNode, ctx.Err()
		default:
		}

		supportsVision := false
		if h.Config != nil {
			supportsVision = h.Config.SupportsVision()
		}

		contextNodeID := userNode.ID
		if asstNode != nil {
			if latest, err := h.Manager.GetNode(asstNode.ID); err == nil && latest != nil {
				asstNode = latest
			}
			contextNodeID = asstNode.ID
		}

		messages, err := h.Manager.BuildLLMContext(contextNodeID, supportsVision)
		if err != nil {
			emit(HarnessEvent{Kind: HarnessEventError, Err: fmt.Errorf("context error: %w", err)})
			return asstNode, err
		}

		// Intra-turn working memory continuity:
		// Attach in-flight thoughts to active assistant messages (after the active user turn)
		// so reasoning models (Gemma 4, DeepSeek-R1) maintain continuous awareness of their plan
		// across multi-step tool iterations without polluting historical turns.
		if asstNode != nil && len(segments) > 0 {
			lastUserIdx := -1
			for mIdx := len(messages) - 1; mIdx >= 0; mIdx-- {
				if messages[mIdx].Role == domain.RoleUser {
					lastUserIdx = mIdx
					break
				}
			}
			segIdx := 0
			for mIdx := lastUserIdx + 1; mIdx < len(messages); mIdx++ {
				if messages[mIdx].Role == domain.RoleAssistant && len(messages[mIdx].ToolCalls) > 0 {
					if segIdx < len(segments) {
						messages[mIdx].Thought = segments[segIdx].Thought
						segIdx++
					}
				}
			}
		}

		var toolSpecs []domain.ToolSpec
		if h.Manager.Registry != nil {
			policy := ""
			if h.Config != nil {
				policy = h.Config.GetSandboxPolicy()
			}
			toolSpecs = h.Manager.Registry.GetToolSpecsForPolicy(policy)
		}

		// Circuit Breaker 1: Runway Wrap-Up
		// On the final iteration of the runway (depth >= maxDepth - 1), suppress tools.
		// This forces the model to synthesize a final natural language response rather
		// than initiating a tool call that would be truncated abruptly without execution.
		if depth >= maxDepth-1 {
			toolSpecs = nil
		}

		// Circuit Breaker 2: Context Budget Exhaustion
		// If context fill ratio reaches or exceeds 85% capacity during multi-turn tool execution,
		// suppress tools to force a natural language summary before context overflow errors occur.
		if depth > 0 && h.Manager != nil {
			if fillRatio, _, err := h.Manager.EstimateContextFill(contextNodeID); err == nil && fillRatio >= 0.85 {
				toolSpecs = nil
			}
		}

		stepPayloads = append(stepPayloads, CanonicalPromptPayload(messages))
		lastMessages = messages
		lastToolSpecs = toolSpecs

		contentChan, thoughtChan, toolCallsChan, errChan := h.Provider.GenerateResponseStream(ctx, messages, toolSpecs)

		var fullContent strings.Builder
		var fullThought strings.Builder
		var accumulatedToolCalls []domain.ToolCall

		for contentChan != nil || thoughtChan != nil || toolCallsChan != nil || errChan != nil {
			select {
			case <-ctx.Done():
				emit(HarnessEvent{Kind: HarnessEventError, Err: ctx.Err()})
				return asstNode, ctx.Err()

			case thought, ok := <-thoughtChan:
				if !ok {
					thoughtChan = nil
				} else if thought != "" {
					fullThought.WriteString(thought)
					emit(HarnessEvent{Kind: HarnessEventThought, Chunk: thought})
				}

			case chunk, ok := <-contentChan:
				if !ok {
					contentChan = nil
				} else if chunk != "" {
					fullContent.WriteString(chunk)
					emit(HarnessEvent{Kind: HarnessEventToken, Chunk: chunk})
				}

			case toolCalls, ok := <-toolCallsChan:
				if !ok {
					toolCallsChan = nil
				} else if len(toolCalls) > 0 {
					accumulatedToolCalls = append(accumulatedToolCalls, toolCalls...)
				}

			case streamErr, ok := <-errChan:
				if !ok {
					errChan = nil
				} else if streamErr != nil {
					emit(HarnessEvent{Kind: HarnessEventError, Err: streamErr})
					return asstNode, streamErr
				}
			}
		}

		contentChunk := fullContent.String()
		thoughtChunk := fullThought.String()

		// Fallback: check if model leaked raw tool tokens directly into content (e.g. Gemma <call>...</call>)
		if len(accumulatedToolCalls) == 0 {
			if cleanedContent, rawCalls := ExtractContentToolCalls(contentChunk); len(rawCalls) > 0 {
				contentChunk = cleanedContent
				accumulatedToolCalls = rawCalls
			}
		}

		cleanChunk, sigChunk := ExtractSignat(contentChunk)
		segContent := contentChunk
		if sigChunk != "" {
			segContent = cleanChunk
		}

		segments = append(segments, AssistantSegment{
			Content:   segContent,
			Thought:   thoughtChunk,
			ToolCount: len(accumulatedToolCalls),
		})
		segBytes, _ := json.Marshal(segments)

		if asstNode == nil {
			var err error
			asstNode, err = h.Manager.CreateAssistantNode(
				userNode.ID,
				cleanChunk,
				thoughtChunk,
				accumulatedToolCalls,
				false,
			)
			if err != nil {
				emit(HarnessEvent{Kind: HarnessEventError, Err: fmt.Errorf("failed to persist assistant turn: %w", err)})
				return nil, err
			}
			if asstNode.Metadata == nil {
				asstNode.Metadata = make(map[string]string)
			}
			if sigChunk != "" {
				asstNode.Metadata["signat"] = sigChunk
			}
			asstNode.Metadata["segments"] = string(segBytes)
			_ = h.Manager.Storage.SaveNode(asstNode)

			if h.OnNodeSaved != nil {
				h.OnNodeSaved(asstNode)
			}
		} else {
			if latest, err := h.Manager.GetNode(asstNode.ID); err == nil && latest != nil {
				asstNode = latest
			}
			asstNode.Content += cleanChunk
			asstNode.Thought += thoughtChunk
			asstNode.ToolCalls = append(asstNode.ToolCalls, accumulatedToolCalls...)
			if asstNode.Metadata == nil {
				asstNode.Metadata = make(map[string]string)
			}
			if sigChunk != "" {
				asstNode.Metadata["signat"] = sigChunk
			}
			asstNode.Metadata["segments"] = string(segBytes)
			_ = h.Manager.Storage.SaveNode(asstNode)
		}

		// If no tools were called, generation turn is complete!
		if len(accumulatedToolCalls) == 0 {
			if latest, err := h.Manager.GetNode(asstNode.ID); err == nil && latest != nil {
				asstNode = latest
			}
			// Clean any trailing signat from the final assistant content into metadata
			clean, sig := ExtractSignat(asstNode.Content)
			if sig == "" && asstNode.Metadata != nil {
				sig = asstNode.Metadata["signat"]
			}
			asstNode.Content = clean
			if asstNode.Metadata == nil {
				asstNode.Metadata = make(map[string]string)
			}
			if sig != "" {
				asstNode.Metadata["signat"] = sig
			}
			if len(segments) > 0 {
				lastClean, _ := ExtractSignat(segments[len(segments)-1].Content)
				segments[len(segments)-1].Content = lastClean
				if segJSON, err := json.Marshal(segments); err == nil {
					asstNode.Metadata["segments"] = string(segJSON)
				}
			}
			prov := BuildTurnProvenance(h.Config, h.Manager, stepPayloads, lastMessages, lastToolSpecs, time.Now())
			StampNodeProvenance(asstNode, prov)
			_ = h.Manager.Storage.SaveNode(asstNode)

			if h.Manager != nil && h.Manager.Storage != nil {
				_ = h.Manager.Storage.SaveSessionHead(sessionID, asstNode.ID)
			}

			emit(HarnessEvent{
				Kind: HarnessEventNodeComplete,
				Node: asstNode,
			})
			return asstNode, nil
		}

		// Execute Tool Calls and stream tool results
		for _, call := range accumulatedToolCalls {
			select {
			case <-ctx.Done():
				emit(HarnessEvent{Kind: HarnessEventError, Err: ctx.Err()})
				return asstNode, ctx.Err()
			default:
			}

			var argsMap map[string]interface{}
			_ = json.Unmarshal(call.Function.Arguments, &argsMap)

			emit(HarnessEvent{
				Kind:       HarnessEventToolCall,
				ToolCallID: call.ID,
				ToolName:   call.Function.Name,
				ToolArgs:   argsMap,
			})

			callKey := fmt.Sprintf("%s:%s", call.Function.Name, string(call.Function.Arguments))
			invokedToolArgs[callKey]++

			var result string
			var execErr error
			var errStr string

			if invokedToolArgs[callKey] >= 3 {
				execErr = tools.NewRejectionError(
					"LOOP_CIRCUIT_BREAKER",
					fmt.Sprintf("loop circuit breaker triggered: tool %q invoked with identical arguments 3 times in this turn", call.Function.Name),
					"You already have this output in your context from an earlier step. Proceed with a different tool/arguments or synthesize your final response.",
					"help",
				)
				errStr = execErr.Error()
				result = tools.FormatForModel(execErr)
			} else {
				policy := ""
				if h.Config != nil {
					policy = h.Config.GetSandboxPolicy()
				}

				// Enforce active SandboxPolicy before prompting PermissionGate or invoking the tool (ADR 023)
				policyAllowed := true
				if h.Manager != nil && h.Manager.Registry != nil {
					if t, ok := h.Manager.Registry.Tools[call.Function.Name]; ok && !tools.IsToolAllowedForPolicy(t, policy) {
						policyAllowed = false
					}
				}

				if policyAllowed {
					// Check PermissionGate if tool requires human consent
					requiresGate := false
					if h.Manager != nil && h.Manager.Registry != nil {
						if t, ok := h.Manager.Registry.Tools[call.Function.Name]; ok {
							if t.Interactive || t.Category == domain.CategoryExecute {
								requiresGate = true
							}
						} else {
							requiresGate = true // Unknown tools default to gated
						}
					}

					if requiresGate && h.PermissionGate != nil {
						allowed, gateErr := h.PermissionGate(ctx, sessionID, call)
						if gateErr != nil {
							emit(HarnessEvent{Kind: HarnessEventError, Err: gateErr})
							return asstNode, gateErr
						}
						if !allowed {
							deniedErr := tools.NewRejectionError(
								"PERMISSION_DENIED",
								fmt.Sprintf("User denied execution of tool: %s", call.Function.Name),
								"The operator declined this interactive tool call. Ask how they would like to proceed or switch to read-only sensory tools.",
								"help", "read_file", "grep_search",
							)
							result = tools.FormatForModel(deniedErr)
							deniedObs := domain.ToolObservation{
								ToolCallID: call.ID,
								Result:     result,
								Error:      deniedErr.Error(),
							}
							_ = h.Manager.UpdateAssistantObservationRecord(asstNode.ID, deniedObs)
							if latest, err := h.Manager.GetNode(asstNode.ID); err == nil && latest != nil {
								asstNode = latest
							}
							emit(HarnessEvent{
								Kind:       HarnessEventToolResult,
								ToolCallID: call.ID,
								ToolName:   call.Function.Name,
								ToolResult: result,
							})
							continue
						}
					}
				}

				toolCtx := tools.WithMemoryContext(ctx, sessionID, asstNode.ID)
				result, execErr = h.Manager.ExecuteToolCallWithPolicy(toolCtx, policy, call)
				if execErr != nil {
					errStr = execErr.Error()
					formattedErr := tools.FormatForModel(execErr)
					if strings.TrimSpace(result) != "" {
						result = formattedErr + "\n\n" + result
					} else {
						result = formattedErr
					}
				}
			}

			// Save observation blob out-of-band and construct SmartReceipt (ADR 021)
			var smartReceipt *domain.SmartReceipt
			hasBlob := false
			receiptID := GenerateReceiptID(call.Function.Name, []byte(result))

			if h.Manager != nil && h.Manager.Storage != nil {
				if obsStore, ok := h.Manager.Storage.(storage.ObservationStore); ok && obsStore != nil {
					saveErr := obsStore.SaveObservationBlob(&storage.ObservationBlob{
						ReceiptID: receiptID,
						NodeID:    asstNode.ID,
						CreatedAt: time.Now(),
						Tool:      call.Function.Name,
						Payload:   []byte(result),
					})
					if saveErr == nil {
						hasBlob = true
					}
				}
			}

			var rawArgs map[string]interface{}
			_ = json.Unmarshal(call.Function.Arguments, &rawArgs)
			rcpt := CreateSmartReceipt(call.Function.Name, rawArgs, result, hasBlob)
			smartReceipt = &rcpt

			obsRecord := domain.ToolObservation{
				ToolCallID: call.ID,
				Result:     result,
				Receipt:    smartReceipt,
				BlobID:     receiptID,
				Error:      errStr,
			}

			// Update assistant observations on the unified assistant node
			_ = h.Manager.UpdateAssistantObservationRecord(asstNode.ID, obsRecord)
			if latest, err := h.Manager.GetNode(asstNode.ID); err == nil && latest != nil {
				asstNode = latest
			}

			emit(HarnessEvent{
				Kind:       HarnessEventToolResult,
				ToolCallID: call.ID,
				ToolName:   call.Function.Name,
				ToolResult: result,
				ToolError:  errStr,
			})
		}
	}

	// If maximum depth reached, finalize node and notify completion
	if asstNode != nil {
		if h.Manager != nil && h.Manager.Storage != nil {
			_ = h.Manager.Storage.SaveSessionHead(sessionID, asstNode.ID)
		}
		emit(HarnessEvent{
			Kind: HarnessEventNodeComplete,
			Node: asstNode,
		})
	}

	return asstNode, nil
}
