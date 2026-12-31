package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/storage"
)

// ContextShaper formats and filters an active DAG path into a cache-stable prompt sequence.
// Pure, read-only projection: DAG Path x Budget -> []domain.Message with zero graph or storage mutations.
type ContextShaper interface {
	ShapeContext(ctx context.Context, path []*graph.Node, budget int) ([]domain.Message, error)
}

// FidelityTier represents the retention fidelity for a node in prompt projection.
type FidelityTier int

const (
	FidelityFull FidelityTier = iota
	FidelityMedium
	FidelityLow
	FidelityDrop
)

// String returns a human-readable label for the FidelityTier.
func (t FidelityTier) String() string {
	switch t {
	case FidelityFull:
		return "Full Fidelity"
	case FidelityMedium:
		return "Medium"
	case FidelityLow:
		return "Low (Compact)"
	case FidelityDrop:
		return "Dropped"
	default:
		return "Unknown"
	}
}

func isPinnedNode(node *graph.Node, idx int) bool {
	return idx == 0 || (idx == 1 && node.Role == domain.RoleUser) || node.Role == domain.RoleSystem || node.Role == domain.RoleSummary
}

func nodeCharCost(node *graph.Node) int {
	cost := len(node.Content) + len(node.Thought)
	for _, obs := range node.Observations {
		cost += len(obs.Result)
	}
	if cost == 0 {
		return 1
	}
	return cost
}

// ShapeOptions holds contextual execution parameters for prompt projection.
type ShapeOptions struct {
	SupportsVision   bool
	SignatSteering   bool
	AmbientTelemetry bool
	WorkspaceDir     string
	ClientContext    map[string]string
	MemoryStore      storage.MemoryStore
	HasDelegation    bool
}

type shapeOptionsKey struct{}

// WithShapeOptions attaches ShapeOptions to a context.
func WithShapeOptions(ctx context.Context, opts ShapeOptions) context.Context {
	return context.WithValue(ctx, shapeOptionsKey{}, opts)
}

// ShapeOptionsFromContext retrieves ShapeOptions from a context, or returns false if not set.
func ShapeOptionsFromContext(ctx context.Context) (ShapeOptions, bool) {
	if ctx == nil {
		return ShapeOptions{}, false
	}
	opts, ok := ctx.Value(shapeOptionsKey{}).(ShapeOptions)
	return opts, ok
}

// SigmoidShaper applies a logistic S-curve to conversational distance:
// S(d) = 1 / (1 + e^(k*(d - d0)))
// Provides an active plateau for recent turns, a smooth roll-off, and a stable non-zero floor.
type SigmoidShaper struct {
	Options ShapeOptions
	K       float64 // slope factor (default 0.8)
	D0      float64 // inflection distance (default 6.0)
}

// NewSigmoidShaper creates an initialized SigmoidShaper.
func NewSigmoidShaper(opts ...func(*SigmoidShaper)) *SigmoidShaper {
	s := &SigmoidShaper{
		K:  0.8,
		D0: 6.0,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// EvaluateNode computes the retention score and FidelityTier for a single node under SigmoidShaper.
func (s *SigmoidShaper) EvaluateNode(node *graph.Node, idx int, distance int, fillRatio float64, totalPathLen int) (float64, FidelityTier) {
	// Monotonic Prefix Invariance: Genesis Root & initial user goal are permanently pinned
	if isPinnedNode(node, idx) {
		return math.MaxFloat64, FidelityFull
	}

	d := float64(distance)
	sVal := 1.0 / (1.0 + math.Exp(s.K*(d-s.D0)))

	// Active leaf is always full fidelity
	if distance == 0 {
		return 1.0, FidelityFull
	}

	// Capacity Pressure Check: Under 60% capacity, all public nodes retain full fidelity
	if fillRatio < 0.60 && !node.Internal {
		return sVal, FidelityFull
	}

	if node.Internal {
		cost := nodeCharCost(node)
		internalScore := (0.05 * 1000.0 / float64(cost)) * sVal
		if internalScore <= 0.5 {
			return internalScore, FidelityDrop
		}
		return internalScore, FidelityMedium
	}

	if sVal >= 0.5 {
		return sVal, FidelityFull
	} else if sVal >= 0.15 {
		return sVal, FidelityMedium
	}
	// Stable Floor / Frozen Asymptote: Settles onto discrete low-fidelity baseline
	return sVal, FidelityLow
}

// ShapeContext implements ContextShaper for SigmoidShaper.
func (s *SigmoidShaper) ShapeContext(ctx context.Context, path []*graph.Node, budget int) ([]domain.Message, error) {
	effectiveOpts := s.Options
	if ctxOpts, ok := ShapeOptionsFromContext(ctx); ok {
		effectiveOpts = ctxOpts
	}

	return projectPathToMessages(path, budget, effectiveOpts, func(node *graph.Node, idx int, distance int, fillRatio float64) FidelityTier {
		_, tier := s.EvaluateNode(node, idx, distance, fillRatio, len(path))
		return tier
	})
}

// WindowShaper enforces a strict K-turn sliding window + pinned Genesis root.
// Zero-math, perfectly deterministic boundary for tight context windows.
type WindowShaper struct {
	Options    ShapeOptions
	WindowSize int // default: 10
}

// NewWindowShaper creates an initialized WindowShaper.
func NewWindowShaper(windowSize int, opts ...func(*WindowShaper)) *WindowShaper {
	if windowSize <= 0 {
		windowSize = 10
	}
	s := &WindowShaper{
		WindowSize: windowSize,
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// EvaluateNode computes the retention score and FidelityTier for a single node under WindowShaper.
func (s *WindowShaper) EvaluateNode(node *graph.Node, idx int, distance int, fillRatio float64, totalPathLen int) (float64, FidelityTier) {
	// Monotonic Prefix Invariance: Genesis Root & initial user goal are permanently pinned
	if isPinnedNode(node, idx) {
		return math.MaxFloat64, FidelityFull
	}
	if distance == 0 {
		return 1.0, FidelityFull
	}
	if fillRatio < 0.60 && !node.Internal {
		return 1.0, FidelityFull
	}

	if distance < s.WindowSize {
		if node.Internal {
			if nodeCharCost(node) > 500 {
				return 0.0, FidelityDrop
			}
			return 0.5, FidelityMedium
		}
		return 1.0, FidelityFull
	}

	// Historical turns outside window
	if node.Internal {
		return 0.0, FidelityDrop
	}
	return 0.1, FidelityLow
}

// ShapeContext implements ContextShaper for WindowShaper.
func (s *WindowShaper) ShapeContext(ctx context.Context, path []*graph.Node, budget int) ([]domain.Message, error) {
	effectiveOpts := s.Options
	if ctxOpts, ok := ShapeOptionsFromContext(ctx); ok {
		effectiveOpts = ctxOpts
	}

	return projectPathToMessages(path, budget, effectiveOpts, func(node *graph.Node, idx int, distance int, fillRatio float64) FidelityTier {
		_, tier := s.EvaluateNode(node, idx, distance, fillRatio, len(path))
		return tier
	})
}

// ResonanceShaper refactors the Context Resonance formula into a pure topological decay
// based on turn distance Δd, completely eliminating wall-clock time.Since decay.
type ResonanceShaper struct {
	Options ShapeOptions
}

// NewResonanceShaper creates an initialized ResonanceShaper.
func NewResonanceShaper(opts ...func(*ResonanceShaper)) *ResonanceShaper {
	s := &ResonanceShaper{}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// EvaluateNode computes the retention score and FidelityTier for a single node under ResonanceShaper.
func (s *ResonanceShaper) EvaluateNode(node *graph.Node, idx int, distance int, fillRatio float64, totalPathLen int) (float64, FidelityTier) {
	if isPinnedNode(node, idx) {
		return math.MaxFloat64, FidelityFull
	}
	if distance == 0 {
		return 999.9, FidelityFull
	}

	score := CalculateTopologicalResonanceScore(node, distance, fillRatio, totalPathLen)
	if node.Internal && score <= 0.5 {
		return score, FidelityDrop
	}
	if score > 5.0 {
		return score, FidelityFull
	} else if score > 0.5 {
		return score, FidelityMedium
	}
	return score, FidelityLow
}

// ShapeContext implements ContextShaper for ResonanceShaper.
func (s *ResonanceShaper) ShapeContext(ctx context.Context, path []*graph.Node, budget int) ([]domain.Message, error) {
	effectiveOpts := s.Options
	if ctxOpts, ok := ShapeOptionsFromContext(ctx); ok {
		effectiveOpts = ctxOpts
	}

	return projectPathToMessages(path, budget, effectiveOpts, func(node *graph.Node, idx int, distance int, fillRatio float64) FidelityTier {
		_, tier := s.EvaluateNode(node, idx, distance, fillRatio, len(path))
		return tier
	})
}

// CalculateTopologicalResonanceScore determines the context value of a node based on
// topological weight, compute cost, and turn distance Δd. Wall-clock decay is retired.
func CalculateTopologicalResonanceScore(node *graph.Node, distance int, fillRatio float64, totalPathLen int) float64 {
	if node.Role == domain.RoleSystem || node.Role == domain.RoleSummary {
		return math.MaxFloat64
	}

	// Under 60% context capacity, keep 100% full fidelity across all public historical nodes
	if fillRatio < 0.60 && !node.Internal {
		return 100.0
	}

	weight := 0.7
	switch node.Role {
	case domain.RoleUser:
		weight = 1.0
	case domain.RoleTool:
		weight = 0.5
	}

	if node.Internal {
		weight = 0.05
	}
	if node.Metadata != nil && node.Metadata["bookmarked"] == "true" {
		weight = 2.0
	}

	cost := len(node.Content) + len(node.Thought)
	for _, obs := range node.Observations {
		cost += len(obs.Result)
	}
	if cost == 0 {
		cost = 1
	}

	baseScore := weight * 1000.0 / float64(cost)
	if baseScore > 20.0 {
		baseScore = 20.0
	}

	// Dynamic Grace Window based on capacity pressure
	graceTurns := 3
	kd := 0.3

	if fillRatio < 0.85 {
		// Moderate load (60% - 85%): expand grace turns and slow decay rate
		graceTurns = int(float64(totalPathLen) * 0.5)
		if graceTurns < 5 {
			graceTurns = 5
		}
		kd = 0.1
	}

	if distance < graceTurns {
		return baseScore
	}

	turnsPastGrace := float64(distance - graceTurns + 1)
	decayFactor := math.Exp(-kd * turnsPastGrace)
	return baseScore * decayFactor
}

// NewContextShaper constructs a ContextShaper based on the specified curve type.
// Supported curves: "sigmoid" (default), "window", "resonance" (or "exponential").
func NewContextShaper(shaperType string, opts ShapeOptions) ContextShaper {
	switch strings.ToLower(strings.TrimSpace(shaperType)) {
	case "window":
		w := NewWindowShaper(10)
		w.Options = opts
		return w
	case "resonance", "exponential":
		r := NewResonanceShaper()
		r.Options = opts
		return r
	case "sigmoid", "":
		fallthrough
	default:
		s := NewSigmoidShaper()
		s.Options = opts
		return s
	}
}

// intraTurnCompactionFillThreshold gates rolling observation compaction inside an active
// turn (distance == 0) behind genuine context pressure so multi-hop turns stay append-only
// and preserve near-100% intra-turn KV-cache prefix reuse under normal capacity.
const intraTurnCompactionFillThreshold = 0.60

// estimatePathFillRatio computes the estimated context fill ratio and token count for path,
// applying turn-boundary compaction discounts (distance >= 1) immediately and gating
// intra-turn rolling compaction discounts (distance == 0) behind intraTurnCompactionFillThreshold.
func estimatePathFillRatio(path []*graph.Node, budget int) (fillRatio float64, estimatedTokens int, compactIntraTurn bool) {
	limit := budget
	if limit <= 0 {
		limit = 32768
	}

	var rawChars int
	for i, node := range path {
		distance := len(path) - 1 - i
		rawChars += len(node.Content) + len(node.Thought)
		for _, obs := range node.Observations {
			obsLen := len(obs.Result)
			if distance >= 1 && obsLen > 1000 {
				obsLen = 150 // estimated compacted banner size
			}
			rawChars += obsLen
		}
	}

	rawTokens := int(float64(rawChars) / 3.8)
	if rawTokens < 1 {
		rawTokens = 1
	}
	rawFill := float64(rawTokens) / float64(limit)
	if rawFill < intraTurnCompactionFillThreshold {
		return rawFill, rawTokens, false
	}

	var compactedChars int
	for i, node := range path {
		distance := len(path) - 1 - i
		compactedChars += len(node.Content) + len(node.Thought)
		totalObs := len(node.Observations)
		for j, obs := range node.Observations {
			obsLen := len(obs.Result)
			if distance >= 1 && obsLen > 1000 {
				obsLen = 150
			} else if distance == 0 && totalObs > 2 && j < totalObs-2 && obsLen > 1000 {
				obsLen = 150
			}
			compactedChars += obsLen
		}
	}

	compactedTokens := int(float64(compactedChars) / 3.8)
	if compactedTokens < 1 {
		compactedTokens = 1
	}
	return float64(compactedTokens) / float64(limit), compactedTokens, true
}

// projectPathToMessages is the pure, deterministic projection pipeline transforming a DAG path
// into a sequence of domain.Message models adhering to Monotonic Prefix Invariance.
func projectPathToMessages(
	path []*graph.Node,
	budget int,
	opts ShapeOptions,
	tierFunc func(node *graph.Node, idx int, distance int, fillRatio float64) FidelityTier,
) ([]domain.Message, error) {
	if len(path) == 0 {
		return nil, nil
	}

	fillRatio, _, compactIntraTurn := estimatePathFillRatio(path, budget)

	// Identify the active user turn index (either the leaf RoleUser node, or the parent RoleUser
	// node when the leaf is an in-flight/active RoleAssistant turn during tool execution).
	activeUserIdx := -1
	for idx := len(path) - 1; idx >= 0; idx-- {
		if path[idx].Role == domain.RoleUser {
			activeUserIdx = idx
			break
		}
	}

	var messages []domain.Message
	for i, node := range path {
		distance := len(path) - 1 - i
		tier := tierFunc(node, i, distance, fillRatio)

		if tier == FidelityDrop {
			continue
		}

		if node.Role == domain.RoleAssistant {
			var segments []AssistantSegment
			if node.Metadata != nil && node.Metadata["segments"] != "" {
				_ = json.Unmarshal([]byte(node.Metadata["segments"]), &segments)
			}

			obsMap := make(map[string]domain.ToolObservation, len(node.Observations))
			for _, obs := range node.Observations {
				obsMap[obs.ToolCallID] = obs
			}

			totalCalls := len(node.ToolCalls)
			formatObs := func(toolName string, obs domain.ToolObservation, callIdx int) string {
				rawResult := obs.Result
				byteSize := len(rawResult)
				if obs.Receipt != nil {
					byteSize = obs.Receipt.Bytes
				}

				// Turn-boundary compaction: historical turns (distance >= 1) compact large observations
				if distance >= 1 && byteSize > 1000 {
					return FormatObservationReceipt(toolName, obs)
				}
				// Intra-turn rolling scratchpad compaction: only engage on the active turn (distance == 0)
				// under genuine context pressure (rawFill >= 0.60), keeping multi-hop turns append-only
				// for near-100% KV-cache prefix reuse under normal capacity.
				if compactIntraTurn && distance == 0 && totalCalls > 2 && callIdx < totalCalls-2 && byteSize > 1000 {
					return FormatObservationReceipt(toolName, obs)
				}
				if tier == FidelityFull {
					if fillRatio >= 0.60 && len(rawResult) > 8000 {
						return rawResult[:8000] + "... [truncated]"
					}
					return rawResult
				} else if tier == FidelityMedium {
					if len(rawResult) > 2000 {
						return rawResult[:2000] + "... [truncated]"
					}
					return rawResult
				}
				return FormatObservationReceipt(toolName, obs)
			}

			if len(segments) > 0 {
				tcCursor := 0
				for j, seg := range segments {
					var tCalls []domain.ToolCall
					count := seg.ToolCount
					if count == 0 && tcCursor < len(node.ToolCalls) {
						count = 1
					}
					for k := 0; k < count && tcCursor < len(node.ToolCalls); k++ {
						tCalls = append(tCalls, node.ToolCalls[tcCursor])
						tcCursor++
					}

					content := seg.Content
					if opts.SignatSteering && j == len(segments)-1 && len(tCalls) == 0 && node.Metadata != nil && node.Metadata["signat"] != "" {
						content = content + " " + node.Metadata["signat"]
					}

					msg := domain.Message{
						Role:     domain.RoleAssistant,
						Content:  content,
						Internal: node.Internal,
					}

					msg.ToolCalls = tCalls
					messages = append(messages, msg)

					for k, tc := range tCalls {
						callIdx := tcCursor - len(tCalls) + k
						toolName := tc.Function.Name
						if obs, ok := obsMap[tc.ID]; ok {
							messages = append(messages, domain.Message{
								Role:       domain.RoleTool,
								Content:    formatObs(toolName, obs, callIdx),
								ToolCallID: tc.ID,
								Internal:   node.Internal,
							})
						} else {
							messages = append(messages, domain.Message{
								Role:       domain.RoleTool,
								Content:    fmt.Sprintf("[Tool '%s' execution completed.]", toolName),
								ToolCallID: tc.ID,
								Internal:   node.Internal,
							})
						}
					}
				}

				// Defensive fallback: if there are more ToolCalls than accounted for by segments,
				// emit them sequentially so the model is never blinded to tool execution results.
				for j := tcCursor; j < len(node.ToolCalls); j++ {
					tc := node.ToolCalls[j]
					toolName := tc.Function.Name
					messages = append(messages, domain.Message{
						Role:      domain.RoleAssistant,
						Content:   "",
						Internal:  node.Internal,
						ToolCalls: []domain.ToolCall{tc},
					})

					if obs, ok := obsMap[tc.ID]; ok {
						messages = append(messages, domain.Message{
							Role:       domain.RoleTool,
							Content:    formatObs(toolName, obs, j),
							ToolCallID: tc.ID,
							Internal:   node.Internal,
						})
					} else {
						messages = append(messages, domain.Message{
							Role:       domain.RoleTool,
							Content:    fmt.Sprintf("[Tool '%s' execution completed.]", toolName),
							ToolCallID: tc.ID,
							Internal:   node.Internal,
						})
					}
				}

				continue
			}
		}

		var nodeImages []string
		var metadataText string
		if len(node.Images) > 0 {
			var textParts []string
			for _, imgPath := range node.Images {
				textParts = append(textParts, fmt.Sprintf("[Attached Image: %s]", filepath.Base(imgPath)))
			}
			if len(textParts) > 0 {
				metadataText = "\n\n" + strings.Join(textParts, "\n")
			}
			if opts.SupportsVision {
				nodeImages = node.Images
			}
		}

		signatSuffix := ""
		if opts.SignatSteering && len(node.ToolCalls) == 0 && node.Metadata != nil && node.Metadata["signat"] != "" && (node.Role == domain.RoleAssistant || node.Role == domain.RoleSystem) {
			signatSuffix = " " + node.Metadata["signat"]
		}

		content := node.Content + signatSuffix + metadataText

		// Layered Genesis System Prefix (ADR 003, ADR 014, ADR 022):
		// Assemble static workspace harness contracts and <RECALLED_MEMORIES> BEFORE the Genesis
		// persona so all /persona roots share a common KV-cache prefix, and the specific persona
		// identity sits at the final high-salience boundary of the system block.
		if node.Role == domain.RoleSystem || (i == 0 && node.Role != domain.RoleUser) {
			var contracts []string
			if opts.AmbientTelemetry && !strings.Contains(content, "ADDITIONAL_METADATA") && !strings.Contains(content, "peripheral environmental telemetry") {
				contracts = append(contracts, AmbientTelemetryContract)
			}
			if opts.SignatSteering && !strings.Contains(content, "signat") && !strings.Contains(content, "emoji signature") {
				contracts = append(contracts, SignatSteeringContract)
			}
			if opts.MemoryStore != nil && !strings.Contains(content, "RECALLED_MEMORIES") {
				if recalledBlock := DeriveRecalledMemoriesPrefix(opts.MemoryStore); recalledBlock != "" {
					contracts = append(contracts, MemorySteeringContract+"\n\n"+recalledBlock)
				}
			}
			if opts.HasDelegation && !strings.Contains(content, "spawn_subagent") {
				contracts = append(contracts, DelegationSteeringContract)
			}
			if len(contracts) > 0 {
				prefix := strings.Join(contracts, "\n\n")
				if content != "" {
					content = prefix + "\n\n" + content
				} else {
					content = prefix
				}
			}
		}

		// Ephemeral Leaf Telemetry Envelope (ADR 003 Synthesis):
		// Wrap only the active user turn (i == activeUserIdx) in <ADDITIONAL_METADATA> and <USER_REQUEST>,
		// pinned to node.Timestamp so intra-turn tool hops preserve 100% KV-cache prefix invariance
		// and situational context across multi-step tool chains.
		// Historical user turns (i < activeUserIdx) remain 100% clean, un-bumpered user text.
		if opts.AmbientTelemetry && i == activeUserIdx && node.Role == domain.RoleUser {
			telem := DeriveAmbientTelemetryAt(opts.WorkspaceDir, opts.ClientContext, node.Timestamp)
			content = FormatTelemetryEnvelope(content, telem)
		}

		msg := domain.Message{
			ID:         node.ID,
			ParentID:   node.ParentID,
			Role:       node.Role,
			Content:    content,
			ToolCallID: node.ToolCallID,
			Internal:   node.Internal,
			Images:     nodeImages,
		}

		if distance >= 1 && len(node.Observations) > 0 {
			// Older turns (distance >= 1): compact large tool observations (ephemeral scratchpad)
			msg.ToolCalls = node.ToolCalls
			msg.Observations = make([]domain.ToolObservation, len(node.Observations))
			for j, obs := range node.Observations {
				toolName := "unknown_tool"
				for _, tc := range node.ToolCalls {
					if tc.ID == obs.ToolCallID {
						toolName = tc.Function.Name
						break
					}
				}
				truncatedResult := obs.Result
				byteSize := len(truncatedResult)
				if obs.Receipt != nil {
					byteSize = obs.Receipt.Bytes
				}
				if byteSize > 1000 {
					truncatedResult = FormatObservationReceipt(toolName, obs)
				}
				msg.Observations[j] = domain.ToolObservation{
					ToolCallID: obs.ToolCallID,
					Result:     truncatedResult,
					Receipt:    obs.Receipt,
					BlobID:     obs.BlobID,
					ExitCode:   obs.ExitCode,
					Error:      obs.Error,
				}
			}
		} else if tier == FidelityFull {
			// Keep full fidelity observations, but apply intra-turn rolling compaction for distance == 0
			msg.ToolCalls = node.ToolCalls
			msg.Observations = make([]domain.ToolObservation, len(node.Observations))
			totalObs := len(node.Observations)
			for j, obs := range node.Observations {
				toolName := "unknown_tool"
				for _, tc := range node.ToolCalls {
					if tc.ID == obs.ToolCallID {
						toolName = tc.Function.Name
						break
					}
				}
				truncatedResult := obs.Result
				byteSize := len(truncatedResult)
				if obs.Receipt != nil {
					byteSize = obs.Receipt.Bytes
				}
				if compactIntraTurn && distance == 0 && totalObs > 2 && j < totalObs-2 && byteSize > 1000 {
					truncatedResult = FormatObservationReceipt(toolName, obs)
				} else if fillRatio >= 0.60 && len(truncatedResult) > 8000 {
					truncatedResult = truncatedResult[:8000] + "... [truncated]"
				}
				msg.Observations[j] = domain.ToolObservation{
					ToolCallID: obs.ToolCallID,
					Result:     truncatedResult,
					Receipt:    obs.Receipt,
					BlobID:     obs.BlobID,
					ExitCode:   obs.ExitCode,
					Error:      obs.Error,
				}
			}
		} else if tier == FidelityMedium {
			// Medium fidelity: strip thought, truncate observations to 2000 chars
			msg.ToolCalls = node.ToolCalls
			msg.Observations = make([]domain.ToolObservation, len(node.Observations))
			for j, obs := range node.Observations {
				truncatedResult := obs.Result
				if len(truncatedResult) > 2000 {
					truncatedResult = truncatedResult[:2000] + "... [truncated]"
				}
				msg.Observations[j] = domain.ToolObservation{
					ToolCallID: obs.ToolCallID,
					Result:     truncatedResult,
					Receipt:    obs.Receipt,
					BlobID:     obs.BlobID,
					ExitCode:   obs.ExitCode,
					Error:      obs.Error,
				}
			}
		} else {
			// Low fidelity: keep core dialogue, but crush observations with banner retention
			msg.ToolCalls = node.ToolCalls
			msg.Observations = make([]domain.ToolObservation, len(node.Observations))
			for j, obs := range node.Observations {
				toolName := "unknown_tool"
				for _, tc := range node.ToolCalls {
					if tc.ID == obs.ToolCallID {
						toolName = tc.Function.Name
						break
					}
				}
				msg.Observations[j] = domain.ToolObservation{
					ToolCallID: obs.ToolCallID,
					Result:     FormatObservationReceipt(toolName, obs),
					Receipt:    obs.Receipt,
					BlobID:     obs.BlobID,
					ExitCode:   obs.ExitCode,
					Error:      obs.Error,
				}
			}
		}

		messages = append(messages, msg)

		// Unpack assistant observations as subsequent RoleTool messages for standard provider compliance
		if node.Role == domain.RoleAssistant {
			for _, obs := range msg.Observations {
				messages = append(messages, domain.Message{
					Role:       domain.RoleTool,
					Content:    obs.Result,
					ToolCallID: obs.ToolCallID,
					Internal:   node.Internal,
				})
			}
		}
	}

	return messages, nil
}
