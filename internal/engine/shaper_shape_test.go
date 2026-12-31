package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/graph"
)

// serializePromptMessages renders []domain.Message into a deterministic canonical string
// for measuring longest-common-prefix KV-cache reuse between consecutive turns.
func serializePromptMessages(msgs []domain.Message) string {
	b, _ := json.Marshal(msgs)
	return string(b)
}

// commonPrefixRatio returns len(longestCommonPrefix(prev, curr)) / len(prev),
// matching the KV-cache prefix reuse metric used in ADR-0002 shape tests.
func commonPrefixRatio(prev, curr string) float64 {
	if len(prev) == 0 {
		return 1.0
	}
	limit := len(prev)
	if len(curr) < limit {
		limit = len(curr)
	}
	match := 0
	for match < limit && prev[match] == curr[match] {
		match++
	}
	return float64(match) / float64(len(prev))
}

func totalPromptChars(msgs []domain.Message) int {
	total := 0
	for _, m := range msgs {
		total += len(m.Content) + len(m.Thought)
		for _, tc := range m.ToolCalls {
			total += len(tc.Function.Name) + len(tc.Function.Arguments)
		}
	}
	return total
}

// buildSyntheticToolTrajectory builds a deterministic 12-turn DAG path
// (Genesis system root + user goal + 10 user/assistant tool-heavy pairs).
func buildSyntheticToolTrajectory(pairs int) []*graph.Node {
	base := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	path := []*graph.Node{
		{
			ID:        "root",
			Role:      domain.RoleSystem,
			Content:   "You are a precise systems engineering assistant.",
			Timestamp: base,
		},
		{
			ID:        "goal",
			ParentID:  "root",
			Role:      domain.RoleUser,
			Content:   "Audit the repository for KV-cache prefix stability.",
			Timestamp: base.Add(1 * time.Minute),
		},
	}

	parentID := "goal"
	for i := 1; i <= pairs; i++ {
		uNode := &graph.Node{
			ID:        fmt.Sprintf("user_%02d", i),
			ParentID:  parentID,
			Role:      domain.RoleUser,
			Content:   fmt.Sprintf("Inspect module %02d and summarize findings.", i),
			Timestamp: base.Add(time.Duration(2*i) * time.Minute),
		}
		path = append(path, uNode)
		parentID = uNode.ID

		callID := fmt.Sprintf("call_%02d", i)
		aNode := &graph.Node{
			ID:        fmt.Sprintf("asst_%02d", i),
			ParentID:  parentID,
			Role:      domain.RoleAssistant,
			Content:   fmt.Sprintf("Reviewed module %02d; no blocking issues found.", i),
			Timestamp: base.Add(time.Duration(2*i+1) * time.Minute),
			ToolCalls: []domain.ToolCall{
				{
					ID:   callID,
					Type: "function",
					Function: struct {
						Name      string          `json:"name"`
						Arguments json.RawMessage `json:"arguments"`
					}{
						Name:      "read_file",
						Arguments: json.RawMessage(fmt.Sprintf(`{"path":"pkg/mod_%02d.go"}`, i)),
					},
				},
			},
			Observations: []domain.ToolObservation{
				{
					ToolCallID: callID,
					Result:     strings.Repeat(fmt.Sprintf("module_%02d_payload_line ", i), 50), // ~1.2 KB per turn
				},
			},
		}
		path = append(path, aNode)
		parentID = aNode.ID
	}
	return path
}

func rawTrajectoryChars(path []*graph.Node) int {
	total := 0
	for _, n := range path {
		total += len(n.Content) + len(n.Thought)
		for _, tc := range n.ToolCalls {
			total += len(tc.Function.Name) + len(tc.Function.Arguments)
		}
		for _, obs := range n.Observations {
			total += len(obs.Result)
		}
	}
	return total
}

// TestShape_TurnOverTurnKVPrefixReuse verifies ADR-0002 turn-over-turn KV-prefix reuse
// across conversational turns, large-observation SmartReceipt compaction, and tight budget pressure.
func TestShape_TurnOverTurnKVPrefixReuse(t *testing.T) {
	curves := []string{"sigmoid", "window", "resonance"}

	// 1. Conversational & compact-observation turns (<=1KB) under normal capacity must stay ~100% prefix-stable.
	t.Run("normal_capacity_near_perfect_kv_reuse", func(t *testing.T) {
		const normalBudget = 32768
		base := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
		convPath := []*graph.Node{
			{ID: "root", Role: domain.RoleSystem, Content: "You are a precise systems engineering assistant.", Timestamp: base},
			{ID: "goal", ParentID: "root", Role: domain.RoleUser, Content: "Let's discuss KV-cache stability.", Timestamp: base.Add(time.Minute)},
		}
		parent := "goal"
		for i := 1; i <= 10; i++ {
			u := &graph.Node{ID: fmt.Sprintf("u_%02d", i), ParentID: parent, Role: domain.RoleUser, Content: fmt.Sprintf("Question %02d about cache prefixes.", i), Timestamp: base.Add(time.Duration(2*i) * time.Minute)}
			convPath = append(convPath, u)
			parent = u.ID
			a := &graph.Node{ID: fmt.Sprintf("a_%02d", i), ParentID: parent, Role: domain.RoleAssistant, Content: fmt.Sprintf("Answer %02d confirming stable prefix.", i), Timestamp: base.Add(time.Duration(2*i+1) * time.Minute)}
			convPath = append(convPath, a)
			parent = a.ID
		}

		for _, curve := range curves {
			shaper := NewContextShaper(curve, ShapeOptions{})
			var prev string
			var sumReuse float64
			minReuse := 1.0
			transitions := 0

			for end := 4; end <= len(convPath); end += 2 {
				msgs, err := shaper.ShapeContext(context.Background(), convPath[:end], normalBudget)
				if err != nil {
					t.Fatalf("[%s] ShapeContext(end=%d) failed: %v", curve, end, err)
				}
				curr := serializePromptMessages(msgs)
				if prev != "" {
					ratio := commonPrefixRatio(prev, curr)
					sumReuse += ratio
					if ratio < minReuse {
						minReuse = ratio
					}
					transitions++
				}
				prev = curr
			}

			avgReuse := sumReuse / float64(transitions)
			t.Logf("[normal conv budget=%d] %-9s avg_kv_reuse=%.4f min_kv_reuse=%.4f (%d transitions)",
				normalBudget, curve, avgReuse, minReuse, transitions)

			if avgReuse < 0.95 {
				t.Errorf("[%s] expected avg_kv_reuse >= 0.95 for normal turns, got %.4f (min=%.4f)", curve, avgReuse, minReuse)
			}
			if minReuse < 0.90 {
				t.Errorf("[%s] expected min_kv_reuse >= 0.90 for normal turns, got %.4f", curve, minReuse)
			}
		}
	})

	// 2. Large-observation (>1KB) SmartReceipt compaction:
	// Once a turn crosses distance >= 1 and compacts to a SmartReceipt, its prefix must remain
	// permanently immutable and turn-over-turn kv_reuse must converge upward as history grows.
	t.Run("large_observation_receipt_convergence", func(t *testing.T) {
		fullPath := buildSyntheticToolTrajectory(10)
		const normalBudget = 32768
		for _, curve := range curves {
			shaper := NewContextShaper(curve, ShapeOptions{})
			var prev string
			var ratios []float64

			for end := 4; end <= len(fullPath); end += 2 {
				msgs, err := shaper.ShapeContext(context.Background(), fullPath[:end], normalBudget)
				if err != nil {
					t.Fatalf("[%s] ShapeContext(end=%d) failed: %v", curve, end, err)
				}
				curr := serializePromptMessages(msgs)
				if prev != "" {
					ratios = append(ratios, commonPrefixRatio(prev, curr))
				}
				prev = curr
			}

			firstRatio := ratios[0]
			lastRatio := ratios[len(ratios)-1]
			var sum float64
			for _, r := range ratios {
				sum += r
			}
			avg := sum / float64(len(ratios))
			t.Logf("[large-obs receipts] %-9s first_kv_reuse=%.4f last_kv_reuse=%.4f avg=%.4f (%d transitions)",
				curve, firstRatio, lastRatio, avg, len(ratios))

			if lastRatio <= firstRatio {
				t.Errorf("[%s] expected kv_reuse to converge upward as compacted history grows: first=%.4f, last=%.4f",
					curve, firstRatio, lastRatio)
			}
			if lastRatio < 0.70 {
				t.Errorf("[%s] expected final-transition kv_reuse >= 0.70, got %.4f", curve, lastRatio)
			}
		}
	})

	// 3. Under tight capacity pressure, measure and assert peak_chars < raw across all curves.
	t.Run("pressured_capacity_telemetry", func(t *testing.T) {
		fullPath := buildSyntheticToolTrajectory(10)
		const tightBudget = 1500
		rawPeak := rawTrajectoryChars(fullPath)
		for _, curve := range curves {
			shaper := NewContextShaper(curve, ShapeOptions{})
			var prev string
			var sumReuse float64
			minReuse := 1.0
			peakChars := 0
			transitions := 0

			for end := 4; end <= len(fullPath); end += 2 {
				msgs, err := shaper.ShapeContext(context.Background(), fullPath[:end], tightBudget)
				if err != nil {
					t.Fatalf("[%s] ShapeContext(end=%d) failed: %v", curve, end, err)
				}
				if c := totalPromptChars(msgs); c > peakChars {
					peakChars = c
				}
				curr := serializePromptMessages(msgs)
				if prev != "" {
					ratio := commonPrefixRatio(prev, curr)
					sumReuse += ratio
					if ratio < minReuse {
						minReuse = ratio
					}
					transitions++
				}
				prev = curr
			}

			avgReuse := sumReuse / float64(transitions)
			t.Logf("[pressured budget=%d] %-9s avg_kv_reuse=%.4f min_kv_reuse=%.4f peak_chars=%d (raw=%d)",
				tightBudget, curve, avgReuse, minReuse, peakChars, rawPeak)

			if peakChars >= rawPeak {
				t.Errorf("[%s] expected pressured peak_chars (%d) < raw (%d)", curve, peakChars, rawPeak)
			}
		}
	})
}

// TestShape_PeakContextBoundedBelowRaw asserts the ADR-0002 relational contract:
// under capacity pressure, every shaper strictly reduces peak context below raw
// while preserving the Genesis root, initial user goal, and active leaf.
func TestShape_PeakContextBoundedBelowRaw(t *testing.T) {
	fullPath := buildSyntheticToolTrajectory(10)
	rawChars := rawTrajectoryChars(fullPath)
	const tightBudget = 1200

	for _, curve := range []string{"sigmoid", "window", "resonance"} {
		t.Run(curve, func(t *testing.T) {
			shaper := NewContextShaper(curve, ShapeOptions{})
			msgs, err := shaper.ShapeContext(context.Background(), fullPath, tightBudget)
			if err != nil {
				t.Fatalf("[%s] ShapeContext failed: %v", curve, err)
			}

			shapedChars := totalPromptChars(msgs)
			t.Logf("[%s] shaped_chars=%d vs raw_chars=%d (%.1f%% reduction)",
				curve, shapedChars, rawChars, 100.0*(1.0-float64(shapedChars)/float64(rawChars)))

			if shapedChars >= rawChars {
				t.Errorf("[%s] expected shaped_chars (%d) < raw_chars (%d)", curve, shapedChars, rawChars)
			}
			if len(msgs) < 3 {
				t.Fatalf("[%s] expected at least root + goal + leaf, got %d messages", curve, len(msgs))
			}
			if msgs[0].Role != domain.RoleSystem || !strings.Contains(msgs[0].Content, "precise systems engineering assistant") {
				t.Errorf("[%s] Genesis system root lost or mutated: %+v", curve, msgs[0])
			}
			if msgs[1].Role != domain.RoleUser || !strings.Contains(msgs[1].Content, "Audit the repository") {
				t.Errorf("[%s] Initial user goal lost or mutated: %+v", curve, msgs[1])
			}

			// Active leaf (last node in fullPath) must remain present
			foundLeaf := false
			for _, m := range msgs {
				if strings.Contains(m.Content, "Reviewed module 10") {
					foundLeaf = true
					break
				}
			}
			if !foundLeaf {
				t.Errorf("[%s] active leaf content disappeared under pressure", curve)
			}
		})
	}
}

// TestShape_EphemeralLeafTelemetryEvaporation asserts that ambient leaf telemetry
// (<ADDITIONAL_METADATA>) attaches only to the active leaf and evaporates cleanly
// from older turns as the conversation grows, preserving Genesis root invariance.
func TestShape_EphemeralLeafTelemetryEvaporation(t *testing.T) {
	fullPath := buildSyntheticToolTrajectory(6)
	opts := ShapeOptions{
		AmbientTelemetry: true,
		SignatSteering:   true,
		ClientContext: map[string]string{
			"cwd":        "/Users/bart/Code/please",
			"git_branch": "main",
		},
	}

	for _, curve := range []string{"sigmoid", "window", "resonance"} {
		t.Run(curve, func(t *testing.T) {
			shaper := NewContextShaper(curve, opts)

			var genesisSystem string
			// Step across user turns (odd indices >= 3) where active leaf is RoleUser
			for end := 3; end <= len(fullPath); end += 2 {
				msgs, err := shaper.ShapeContext(context.Background(), fullPath[:end], 32768)
				if err != nil {
					t.Fatalf("[%s] ShapeContext(end=%d) failed: %v", curve, end, err)
				}
				if len(msgs) < 2 {
					t.Fatalf("[%s] unexpected short message list: %d", curve, len(msgs))
				}

				if genesisSystem == "" {
					genesisSystem = msgs[0].Content
				} else if msgs[0].Content != genesisSystem {
					t.Errorf("[%s] Genesis system prompt mutated at end=%d", curve, end)
				}

				// Historical non-system messages (idx 1..len-2) must NEVER contain <ADDITIONAL_METADATA>
				// (idx 0 is the static Genesis system prompt containing AmbientTelemetryContract documentation).
				for i := 1; i < len(msgs)-1; i++ {
					if strings.Contains(msgs[i].Content, "<ADDITIONAL_METADATA>") {
						t.Errorf("[%s] stale <ADDITIONAL_METADATA> leaked into historical msg[%d] at end=%d", curve, i, end)
					}
				}

				// Active user leaf SHOULD carry <ADDITIONAL_METADATA>
				last := msgs[len(msgs)-1]
				if !strings.Contains(last.Content, "<ADDITIONAL_METADATA>") {
					t.Errorf("[%s] active user leaf missing <ADDITIONAL_METADATA> at end=%d: %q", curve, end, last.Content)
				}
			}
		})
	}
}

// TestShape_ToolCallObservationPairingIntegrity verifies that no compaction curve
// ever orphans a RoleTool message from its preceding RoleAssistant ToolCallID.
func TestShape_ToolCallObservationPairingIntegrity(t *testing.T) {
	fullPath := buildSyntheticToolTrajectory(10)
	budgets := []int{32768, 2500, 1000}

	for _, curve := range []string{"sigmoid", "window", "resonance"} {
		for _, budget := range budgets {
			t.Run(fmt.Sprintf("%s_budget_%d", curve, budget), func(t *testing.T) {
				shaper := NewContextShaper(curve, ShapeOptions{})
				msgs, err := shaper.ShapeContext(context.Background(), fullPath, budget)
				if err != nil {
					t.Fatalf("ShapeContext failed: %v", err)
				}
				if len(msgs) == 0 || msgs[0].Role != domain.RoleSystem {
					t.Fatalf("expected RoleSystem at index 0, got %+v", msgs)
				}

				seenCalls := make(map[string]bool)
				for i, m := range msgs {
					if m.Role == domain.RoleAssistant {
						for _, tc := range m.ToolCalls {
							seenCalls[tc.ID] = true
						}
					}
					if m.Role == domain.RoleTool {
						if m.ToolCallID == "" {
							t.Errorf("msg[%d] RoleTool has empty ToolCallID", i)
						} else if !seenCalls[m.ToolCallID] {
							t.Errorf("msg[%d] orphaned RoleTool referencing unseen ToolCallID %q", i, m.ToolCallID)
						}
					}
				}
			})
		}
	}
}

// TestShape_IntraTurnKVPrefixReuse verifies the ADR-0002 intra-turn KV-cache prefix invariant:
// under normal capacity (rawFill < 0.60), sequential multi-hop tool calls (>1 KB each) inside a
// single active turn remain strictly append-only (minReuse >= 0.99 across hops 1..6), while
// under high context pressure (rawFill >= 0.60), rolling compaction engages as a safety valve.
func TestShape_IntraTurnKVPrefixReuse(t *testing.T) {
	curves := []string{"sigmoid", "window", "resonance"}

	buildActiveTurnPath := func(hops int) []*graph.Node {
		base := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
		root := &graph.Node{
			ID:        "root",
			Role:      domain.RoleSystem,
			Content:   "You are a precise systems engineering assistant.",
			Timestamp: base,
		}
		user := &graph.Node{
			ID:        "user_01",
			ParentID:  "root",
			Role:      domain.RoleUser,
			Content:   "Read six files and compare them in a single turn.",
			Timestamp: base.Add(time.Minute),
		}
		asst := &graph.Node{
			ID:        "asst_01",
			ParentID:  "user_01",
			Role:      domain.RoleAssistant,
			Timestamp: base.Add(2 * time.Minute),
			Metadata:  make(map[string]string),
		}
		var segments []AssistantSegment
		for i := 1; i <= hops; i++ {
			callID := fmt.Sprintf("call_%d", i)
			asst.ToolCalls = append(asst.ToolCalls, domain.ToolCall{
				ID:   callID,
				Type: "function",
				Function: struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				}{
					Name:      "read_file",
					Arguments: json.RawMessage(fmt.Sprintf(`{"path":"pkg/file_%d.go"}`, i)),
				},
			})
			asst.Observations = append(asst.Observations, domain.ToolObservation{
				ToolCallID: callID,
				Result:     strings.Repeat(fmt.Sprintf("file_%d_line_payload_value ", i), 90), // ~2.4 KB per hop
			})
			segments = append(segments, AssistantSegment{
				Content:   fmt.Sprintf("Inspecting file %d.", i),
				Thought:   fmt.Sprintf("Reading file %d for comparison.", i),
				ToolCount: 1,
			})
		}
		segJSON, _ := json.Marshal(segments)
		asst.Metadata["segments"] = string(segJSON)
		return []*graph.Node{root, user, asst}
	}

	t.Run("normal_capacity_append_only_kv_reuse", func(t *testing.T) {
		const normalBudget = 32768
		for _, curve := range curves {
			shaper := NewContextShaper(curve, ShapeOptions{})
			var prev string
			minReuse := 1.0
			var ratios []float64
			var lastMsgs []domain.Message

			for hop := 1; hop <= 6; hop++ {
				path := buildActiveTurnPath(hop)
				msgs, err := shaper.ShapeContext(context.Background(), path, normalBudget)
				if err != nil {
					t.Fatalf("[%s] ShapeContext(hop=%d) failed: %v", curve, hop, err)
				}
				curr := serializePromptMessages(msgs)
				if prev != "" {
					r := commonPrefixRatio(prev, curr)
					ratios = append(ratios, r)
					if r < minReuse {
						minReuse = r
					}
				}
				prev = curr
				lastMsgs = msgs
			}

			t.Logf("[intra-turn normal budget=%d] %-9s min_kv_reuse=%.4f per_hop=%v", normalBudget, curve, minReuse, ratios)
			if minReuse < 0.99 {
				t.Errorf("[%s] expected append-only intra-turn min_kv_reuse >= 0.99 across hops 1..6, got %.4f (ratios=%v)", curve, minReuse, ratios)
			}

			obsSeen := 0
			for _, m := range lastMsgs {
				if m.Role == domain.RoleTool {
					obsSeen++
					if strings.Contains(m.Content, "Detailed results omitted") {
						t.Errorf("[%s] expected %s to remain uncompacted under normal capacity, got: %s", curve, m.ToolCallID, m.Content)
					}
				}
			}
			if obsSeen != 6 {
				t.Errorf("[%s] expected 6 tool observations on hop 6, got %d", curve, obsSeen)
			}
		}
	})

	t.Run("high_pressure_safety_valve_bounds_context", func(t *testing.T) {
		const tightBudget = 3000
		path := buildActiveTurnPath(6)
		rawChars := rawTrajectoryChars(path)

		for _, curve := range curves {
			shaper := NewContextShaper(curve, ShapeOptions{})
			msgs, err := shaper.ShapeContext(context.Background(), path, tightBudget)
			if err != nil {
				t.Fatalf("[%s] ShapeContext(hop=6, tight) failed: %v", curve, err)
			}
			shapedChars := totalPromptChars(msgs)
			t.Logf("[intra-turn pressured budget=%d] %-9s shaped_chars=%d raw_chars=%d", tightBudget, curve, shapedChars, rawChars)
			if shapedChars >= rawChars {
				t.Errorf("[%s] expected pressured shaped_chars (%d) < raw_chars (%d)", curve, shapedChars, rawChars)
			}

			obsMap := make(map[string]string)
			for _, m := range msgs {
				if m.Role == domain.RoleTool {
					obsMap[m.ToolCallID] = m.Content
				}
			}
			for i := 1; i <= 4; i++ {
				id := fmt.Sprintf("call_%d", i)
				if !strings.Contains(obsMap[id], "Detailed results omitted") {
					t.Errorf("[%s] expected %s to be compacted under high pressure, got: %s", curve, id, obsMap[id])
				}
			}
			for i := 5; i <= 6; i++ {
				id := fmt.Sprintf("call_%d", i)
				want := fmt.Sprintf("file_%d_line_payload_value", i)
				if !strings.Contains(obsMap[id], want) {
					t.Errorf("[%s] expected %s to retain full fidelity under high pressure, got: %s", curve, id, obsMap[id])
				}
			}
		}
	})
}
