package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/providers"
	"github.com/bartkleypas/please/internal/storage"
)

func TestManager_Validation(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})

	tests := []struct {
		name    string
		fn      func() error
		wantErr string
	}{
		{
			name: "Empty user content",
			fn: func() error {
				_, err := mgr.CreateNode("root", domain.RoleUser, "", false)
				return err
			},
			wantErr: "user message content cannot be empty",
		},
		{
			name: "Self-parenting node",
			fn: func() error {
				// We have to bypass the UUID generation to test ID == ParentID
				// Since CreateNode generates a UUID, we'll test the internal validateNode directly
				node := &graph.Node{ID: "A", ParentID: "A", Role: domain.RoleUser, Content: "Hello"}
				return mgr.validateNode(node)
			},
			wantErr: "node cannot be its own parent",
		},
		{
			name: "Tool node missing ToolCallID",
			fn: func() error {
				_, err := mgr.CreateToolNode("root", "", "result", false)
				return err
			},
			wantErr: "tool node must have a ToolCallID",
		},
		{
			name: "Tool node empty content",
			fn: func() error {
				_, err := mgr.CreateToolNode("root", "call_123", "", false)
				return err
			},
			wantErr: "tool result content cannot be empty",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.fn()
			if err == nil {
				t.Error("expected error, got nil")
				return
			}
			if !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("expected error containing %q, got: %v", tt.wantErr, err)
			}
		})
	}
}

// MockStorage for testing
type MockStorage struct {
	Sessions map[string]string
}

func (s *MockStorage) SaveNode(n *graph.Node) error             { return nil }
func (s *MockStorage) LoadGraph() (*graph.Graph, string, error) { return graph.NewGraph(), "", nil }
func (s *MockStorage) UpdateNodeMetadata(n *graph.Node) error   { return nil }
func (s *MockStorage) UpdateNodeParentID(id, p string) error    { return nil }
func (s *MockStorage) UpdateNodeObservations(id string, obs []domain.ToolObservation) error {
	return nil
}
func (s *MockStorage) GarbageCollect() (int64, error) { return 0, nil }
func (s *MockStorage) SaveSessionHead(sessionID, nodeID string) error {
	if s.Sessions == nil {
		s.Sessions = make(map[string]string)
	}
	s.Sessions[sessionID] = nodeID
	return nil
}
func (s *MockStorage) GetSessionHead(sessionID string) (string, error) {
	if s.Sessions == nil {
		return "", nil
	}
	return s.Sessions[sessionID], nil
}
func (s *MockStorage) ListSessions() (map[string]string, error) {
	if s.Sessions == nil {
		return make(map[string]string), nil
	}
	res := make(map[string]string)
	for k, v := range s.Sessions {
		res[k] = v
	}
	return res, nil
}

func TestManager_ResonanceScoring(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})

	// 1. Create a root system node
	systemNode, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)

	// 2. Test MaxFloat64 for domain.RoleSystem and domain.RoleSummary
	score := mgr.calculateResonanceScore(systemNode, 10, 0.90, 10)
	if score != math.MaxFloat64 {
		t.Errorf("expected MaxFloat64 for system node, got %f", score)
	}

	summaryNode := &graph.Node{
		ID:      "summary_1",
		Role:    domain.RoleSummary,
		Content: "Compacted discussion",
	}
	score = mgr.calculateResonanceScore(summaryNode, 10, 0.90, 10)
	if score != math.MaxFloat64 {
		t.Errorf("expected MaxFloat64 for summary node, got %f", score)
	}

	// 3. Test Grace Window: distance < 3
	// We create a node from 2 hours ago
	oldTime := time.Now().Add(-2 * time.Hour)
	oldUserNode := &graph.Node{
		ID:        "old_user",
		Role:      domain.RoleUser,
		Content:   "Hello",
		Timestamp: oldTime,
	}

	// At distance = 1 (inside grace window), it should have no decay.
	// Base score should be 20.0 (capped max base score)
	scoreGrace := mgr.calculateResonanceScore(oldUserNode, 1, 0.90, 10)
	if math.Abs(scoreGrace-20.0) > 1e-9 {
		t.Errorf("expected base score of 20.0 (no decay in grace window), got %f", scoreGrace)
	}

	// At distance = 3 (outside grace window), it should experience pure turn decay (ADR 020: wall-clock decay retired).
	// turnsPastGrace = 3 - 3 + 1 = 1.
	// decay = e^(-0.3 * 1)
	scoreDecayed := mgr.calculateResonanceScore(oldUserNode, 3, 0.90, 10)
	expectedScore := 20.0 * math.Exp(-0.3*1.0)
	if math.Abs(scoreDecayed-expectedScore) > 1e-2 {
		t.Errorf("expected decayed score around %f, got %f", expectedScore, scoreDecayed)
	}

	// Verify wall-clock immunity (ADR 020): Node created right now yields identical score to node from 2 hours ago
	nowNode := &graph.Node{
		ID:        "now_user",
		Role:      domain.RoleUser,
		Content:   "Hello",
		Timestamp: time.Now(),
	}
	scoreNow := mgr.calculateResonanceScore(nowNode, 3, 0.90, 10)
	if math.Abs(scoreNow-scoreDecayed) > 1e-9 {
		t.Errorf("expected wall-clock invariant score, got %f vs %f", scoreNow, scoreDecayed)
	}
}

func TestManager_BuildLLMContext_FidelityAndToolSummaries(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})
	mgr.NumCtx = 4000 // Force high pressure to test observation crushing

	// Construct a path of nodes standardly
	// 1. Root system node
	n1, _ := mgr.CreateNode("", domain.RoleSystem, "System Prompt", false)

	// 2. Assistant node with large tool calls
	tcs := []domain.ToolCall{
		{
			ID:   "call_abc",
			Type: "function",
			Function: struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}{
				Name:      "read_file",
				Arguments: json.RawMessage(`{"path": "config.go"}`),
			},
		},
	}

	n2, err := mgr.CreateAssistantNode(n1.ID, "Executing read_file...", "", tcs, false)
	if err != nil {
		t.Fatalf("failed to create assistant node 2: %v", err)
	}

	// Add massive observation to force low fidelity
	err = mgr.UpdateAssistantObservations(n2.ID, "call_abc", strings.Repeat("some large output content ", 2000))
	if err != nil {
		t.Fatalf("failed to update observations: %v", err)
	}

	// 3. User node (distance = 2)
	n3, _ := mgr.CreateNode(n2.ID, domain.RoleUser, "Thanks", false)

	// 4. Internal assistant node (distance = 1) - should be dropped completely if low fidelity
	n4, err := mgr.CreateAssistantNode(n3.ID, strings.Repeat("internal thought trace ", 300), "", nil, true)
	if err != nil {
		t.Fatalf("failed to create assistant node 4: %v", err)
	}

	// 5. Leaf assistant node (distance = 0)
	n5, _ := mgr.CreateNode(n4.ID, domain.RoleAssistant, "Final answer", false)

	// Build context from leaf n5
	messages, err := mgr.BuildLLMContext(n5.ID, false)
	if err != nil {
		t.Fatalf("failed to build LLM context: %v", err)
	}

	// Verify path reconstruction size
	// We expect:
	// - System node (retained)
	// - Node 2 (retained: split into 1 assistant message and 1 tool message because it has segments)
	// - Node 3 (retained)
	// - Node 4 (internal, low fidelity, so DROPPED entirely!)
	// - Node 5 (active leaf, retained in high fidelity)
	// Total expected messages = 5
	if len(messages) != 5 {
		t.Fatalf("expected 5 messages in context, got %d", len(messages))
	}

	// Check if internal node (Node 4) was indeed dropped
	for _, msg := range messages {
		if msg.Internal {
			t.Error("expected internal low-fidelity node to be dropped, but it was present")
		}
	}

	// Check Node 2's pruned observation summary
	foundSummary := false
	for _, msg := range messages {
		if msg.Role == domain.RoleTool && msg.ToolCallID == "call_abc" {
			obsResult := msg.Content
			if !strings.Contains(obsResult, "[Tool 'read_file' execution completed. Detailed results omitted. Total size:") {
				t.Errorf("expected informative summary, got: %s", obsResult)
			}
			foundSummary = true
		}
	}
	if !foundSummary {
		t.Error("could not find pruned tool observation message")
	}
}

func TestManager_BuildLLMContext_SequentialSegments(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})

	// 1. Create root node
	n1, _ := mgr.CreateNode("", domain.RoleUser, "Run test", false)

	// 2. Create assistant node with first tool call
	tcs1 := []domain.ToolCall{
		{
			ID:   "call_1",
			Type: "function",
			Function: struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}{
				Name:      "test_tool",
				Arguments: json.RawMessage(`{"arg": 1}`),
			},
		},
	}
	n2, err := mgr.CreateAssistantNode(n1.ID, "", "thought 1", tcs1, false)
	if err != nil {
		t.Fatalf("failed to create assistant node: %v", err)
	}

	// 3. Update with observation 1
	err = mgr.UpdateAssistantObservations(n2.ID, "call_1", "success 1")
	if err != nil {
		t.Fatalf("failed to update observation 1: %v", err)
	}

	// 4. Simulate stream finish for second segment
	// Retrieve node to update segments metadata
	node, err := mgr.GetNode(n2.ID)
	if err != nil {
		t.Fatalf("failed to get node: %v", err)
	}
	node.Content += "Step 1 done. Running test 2."
	node.Thought += "thought 2"
	tcs2 := []domain.ToolCall{
		{
			ID:   "call_2",
			Type: "function",
			Function: struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}{
				Name:      "test_tool",
				Arguments: json.RawMessage(`{"arg": 2}`),
			},
		},
	}
	node.ToolCalls = append(node.ToolCalls, tcs2...)

	// Update segments in metadata manually to match the streaming behavior
	var segments []AssistantSegment
	if segStr, ok := node.Metadata["segments"]; ok && segStr != "" {
		_ = json.Unmarshal([]byte(segStr), &segments)
	}
	segments = append(segments, AssistantSegment{
		Content: "Step 1 done. Running test 2.",
		Thought: "thought 2",
	})
	segJSON, _ := json.Marshal(segments)
	node.Metadata["segments"] = string(segJSON)

	// Update observation 2
	node.Observations = append(node.Observations, domain.ToolObservation{
		ToolCallID: "call_2",
		Result:     "success 2",
	})

	// Save back
	err = mgr.Storage.SaveNode(node)
	if err != nil {
		t.Fatalf("failed to save node: %v", err)
	}

	// 5. Build context
	messages, err := mgr.BuildLLMContext(n2.ID, false)
	if err != nil {
		t.Fatalf("failed to build LLM context: %v", err)
	}

	// Expected messages:
	// - User: "Run test" (1 message)
	// - Assistant: (Segment 0) Content "", Thought "thought 1", ToolCalls ["call_1"] (2 message)
	// - Tool: "success 1", ToolCallID "call_1" (3 message)
	// - Assistant: (Segment 1) Content "Step 1 done...", Thought "thought 2", ToolCalls ["call_2"] (4 message)
	// - Tool: "success 2", ToolCallID "call_2" (5 message)
	// Total expected = 5 messages
	if len(messages) != 5 {
		t.Fatalf("expected 5 messages, got %d", len(messages))
	}

	if messages[0].Role != domain.RoleUser || messages[0].Content != "Run test" {
		t.Errorf("unexpected message 0: %+v", messages[0])
	}
	if messages[1].Role != domain.RoleAssistant || messages[1].Content != "" || len(messages[1].ToolCalls) != 1 || messages[1].ToolCalls[0].ID != "call_1" {
		t.Errorf("unexpected message 1: %+v", messages[1])
	}
	if messages[2].Role != domain.RoleTool || messages[2].Content != "success 1" || messages[2].ToolCallID != "call_1" {
		t.Errorf("unexpected message 2: %+v", messages[2])
	}
	if messages[3].Role != domain.RoleAssistant || messages[3].Content != "Step 1 done. Running test 2." || len(messages[3].ToolCalls) != 1 || messages[3].ToolCalls[0].ID != "call_2" {
		t.Errorf("unexpected message 3: %+v", messages[3])
	}
	if messages[4].Role != domain.RoleTool || messages[4].Content != "success 2" || messages[4].ToolCallID != "call_2" {
		t.Errorf("unexpected message 4: %+v", messages[4])
	}
}

func TestCreateNode_RoleToolAutoGeneratedID(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})

	node, err := mgr.CreateNode("root", domain.RoleTool, "tool output", false)
	if err != nil {
		t.Fatalf("expected no error creating tool node, got: %v", err)
	}

	if node.ToolCallID == "" {
		t.Error("expected ToolCallID to be auto-generated, got empty string")
	}

	if !strings.HasPrefix(node.ToolCallID, "cli_") {
		t.Errorf("expected ToolCallID to start with 'cli_', got: %s", node.ToolCallID)
	}
}

func TestBuildLLMContext_ImageFallbackFlow(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})

	img1 := createTestPNG(t)
	defer os.Remove(img1)

	img2 := createTestPNG(t)
	defer os.Remove(img2)

	node, err := mgr.CreateNode("", domain.RoleUser, "Draw this", false)
	if err != nil {
		t.Fatalf("failed to create node: %v", err)
	}
	mgr.AttachImages(node, []string{img1, img2})
	_ = mgr.Storage.SaveNode(node)

	// --- Case 1: Vision Enabled ---
	messagesVision, err := mgr.BuildLLMContext(node.ID, true)
	if err != nil {
		t.Fatalf("failed to build vision context: %v", err)
	}
	if len(messagesVision) != 1 {
		t.Fatalf("expected 1 message, got %d", len(messagesVision))
	}
	msgV := messagesVision[0]
	if len(msgV.Images) != 2 {
		t.Errorf("expected 2 images in vision payload, got %d", len(msgV.Images))
	}
	if msgV.Images[0] != img1 || msgV.Images[1] != img2 {
		t.Errorf("unexpected image paths: %+v", msgV.Images)
	}
	if !strings.Contains(msgV.Content, filepath.Base(img1)) {
		t.Errorf("expected vision message content to contain image filename, got: %s", msgV.Content)
	}

	// --- Case 2: Vision Disabled (Fallback) ---
	messagesText, err := mgr.BuildLLMContext(node.ID, false)
	if err != nil {
		t.Fatalf("failed to build text fallback context: %v", err)
	}
	if len(messagesText) != 1 {
		t.Fatalf("expected 1 message, got %d", len(messagesText))
	}
	msgT := messagesText[0]
	if len(msgT.Images) != 0 {
		t.Errorf("expected 0 images in text fallback payload, got %d", len(msgT.Images))
	}
	if !strings.Contains(msgT.Content, fmt.Sprintf("[Attached Image: %s]", filepath.Base(img1))) {
		t.Errorf("expected fallback content to contain attached image indicator, got: %s", msgT.Content)
	}
}

func createTestPNG(t *testing.T) string {
	f, err := os.CreateTemp("", "test_img_*.png")
	if err != nil {
		t.Fatalf("failed to create temp file: %v", err)
	}
	defer f.Close()

	var buf bytes.Buffer
	buf.WriteString("\x89PNG\r\n\x1a\n")
	_, err = f.Write(buf.Bytes())
	if err != nil {
		t.Fatalf("failed to write mock PNG bytes: %v", err)
	}
	return f.Name()
}

func TestBuildLLMContext_BudgetAwareRetention(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})
	mgr.NumCtx = 131072 // 128k context window (e.g. Gemma 4)

	// Create 8 deep conversational turns with thoughts
	root, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)
	currID := root.ID

	for i := 1; i <= 8; i++ {
		user, _ := mgr.CreateNode(currID, domain.RoleUser, fmt.Sprintf("User question %d", i), false)
		asst, _ := mgr.CreateAssistantNode(user.ID, fmt.Sprintf("Answer %d", i), fmt.Sprintf("Reasoning thought for turn %d", i), nil, false)
		currID = asst.ID
	}

	// 1. With 128k context, fillRatio < 60% -> All 8 assistant turns are retained in full dialogue fidelity, but thoughts are stripped from LLM prompt context
	messages, err := mgr.BuildLLMContext(currID, false)
	if err != nil {
		t.Fatalf("failed to build LLM context: %v", err)
	}

	asstCount := 0
	thoughtsInContext := 0
	for _, msg := range messages {
		if msg.Role == domain.RoleAssistant {
			asstCount++
			if msg.Thought != "" {
				thoughtsInContext++
			}
		}
	}

	if asstCount != 8 {
		t.Errorf("expected 8 assistant messages, got %d", asstCount)
	}
	if thoughtsInContext != 0 {
		t.Errorf("expected historical thoughts to be stripped from LLM prompt context, but got %d", thoughtsInContext)
	}

	// Verify that thoughts remain 100% preserved in graph/storage for humans
	path, _ := mgr.GetPath(currID)
	for _, n := range path {
		if n.Role == domain.RoleAssistant && n.Thought == "" {
			t.Errorf("expected node in storage to preserve Thought, got empty string")
		}
	}

	// 2. Test tight context capacity (e.g. NumCtx = 50 tokens) -> High pressure triggers pruning
	mgrTight := NewManager(graph.NewGraph(), &MockStorage{})
	mgrTight.NumCtx = 50 // Extremely tight context

	rootTight, _ := mgrTight.CreateNode("", domain.RoleSystem, "System prompt", false)
	currTightID := rootTight.ID
	for i := 1; i <= 8; i++ {
		user, _ := mgrTight.CreateNode(currTightID, domain.RoleUser, fmt.Sprintf("User question %d with long rambling text to consume tokens", i), false)
		asst, _ := mgrTight.CreateAssistantNode(user.ID, fmt.Sprintf("Answer %d", i), fmt.Sprintf("Reasoning thought for turn %d with long text", i), nil, false)
		currTightID = asst.ID
	}

	messagesTight, err := mgrTight.BuildLLMContext(currTightID, false)
	if err != nil {
		t.Fatalf("failed to build tight LLM context: %v", err)
	}

	if len(messagesTight) == 0 {
		t.Errorf("expected non-empty messages under tight context")
	}
}

func TestCompactRangeWithDirective_TrajectoryAndSteering(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})

	root, _ := mgr.CreateNode("", domain.RoleSystem, "You are George 🦉📚", false)
	user1, _ := mgr.CreateNode(root.ID, domain.RoleUser, "Refactor the database schema", false)
	asst1, _ := mgr.CreateAssistantNode(user1.ID, "Schema updated 🛠️💻", "Thinking...", nil, false)
	user2, _ := mgr.CreateNode(asst1.ID, domain.RoleUser, "Verify the queries", false)
	asst2, _ := mgr.CreateAssistantNode(user2.ID, "Queries verified 🔍📁", "Analyzing...", nil, false)

	mockProvider := &providers.MockLLMProvider{
		ResponseContent: "Milestone: Database schema refactored and verified.",
	}

	superNode, err := mgr.CompactRangeWithDirective(
		context.Background(),
		mockProvider,
		[]string{user1.ID, asst1.ID, user2.ID, asst2.ID},
		"focus on database performance",
	)
	if err != nil {
		t.Fatalf("failed to compact range: %v", err)
	}

	// 1. Verify supernode content contains trajectory banner
	if !strings.Contains(superNode.Content, "🎯 Trajectory: 🛠️💻 ➔ 🔍📁") {
		t.Errorf("expected supernode content to contain trajectory header, got: %s", superNode.Content)
	}
	if !strings.Contains(superNode.Content, "Milestone: Database schema refactored and verified.") {
		t.Errorf("expected supernode content to contain summary text, got: %s", superNode.Content)
	}

	// 2. Verify supernode parentage is root
	if superNode.ParentID != root.ID {
		t.Errorf("expected supernode ParentID to be root (%s), got: %s", root.ID, superNode.ParentID)
	}
}

func TestManager_AutonomousVectorLoop_Mock(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})
	mgr.NumCtx = 131072

	// 1. Establish George the Archivist Persona
	root, _ := mgr.CreateNode("", domain.RoleSystem, "You are George the Archivist 🦉📚. Chronicle the workspace.", false)

	// 2. Mission Primer
	primer, _ := mgr.CreateNode(root.ID, domain.RoleUser, "Explore the workspace in 5 turns. Your continuation impulse is 'Please proceed.'", false)
	currID := primer.ID

	// 3. Autonomous 5-turn Vector Loop
	steps := []struct {
		file    string
		signat  string
		thought string
	}{
		{"README.md", "🔍📜", "Analyzing project architecture overview..."},
		{"storage.go", "🛠️💻", "Inspecting SQLite WAL schema and timestamp parsing..."},
		{"server.go", "🔒🛡️", "Verifying PKI certificate generation and SSE event bus..."},
		{"service.go", "🧠📐", "Deducing dynamic context resonance capacity zones..."},
		{"map.go", "🎨✨", "Synthesizing full visual telemetry and TUI tree map..."},
	}

	var turnIDs []string
	turnIDs = append(turnIDs, primer.ID)

	for i, step := range steps {
		userTurn, _ := mgr.CreateNode(currID, domain.RoleUser, "Please proceed.", false)
		turnIDs = append(turnIDs, userTurn.ID)

		tcs := []domain.ToolCall{
			{
				ID:   fmt.Sprintf("call_%d", i+1),
				Type: "function",
				Function: struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				}{
					Name:      "read_file",
					Arguments: json.RawMessage(fmt.Sprintf(`{"path": "%s"}`, step.file)),
				},
			},
		}

		asstContent := fmt.Sprintf("Inspected %s and recorded observations. %s", step.file, step.signat)
		asstTurn, err := mgr.CreateAssistantNode(userTurn.ID, asstContent, step.thought, tcs, false)
		if err != nil {
			t.Fatalf("failed to create assistant node on step %d: %v", i+1, err)
		}
		_ = mgr.UpdateAssistantObservations(asstTurn.ID, fmt.Sprintf("call_%d", i+1), fmt.Sprintf("Content of %s file...", step.file))

		turnIDs = append(turnIDs, asstTurn.ID)
		currID = asstTurn.ID
	}

	// 4. Verify Context Retention Under 128k Headroom
	messages, err := mgr.BuildLLMContext(currID, false)
	if err != nil {
		t.Fatalf("failed to build LLM context: %v", err)
	}

	asstCount := 0
	thoughtsInContext := 0
	for _, msg := range messages {
		if msg.Role == domain.RoleAssistant {
			asstCount++
			if msg.Thought != "" {
				thoughtsInContext++
			}
		}
	}

	if asstCount != 5 {
		t.Errorf("expected 5 assistant turns, got %d", asstCount)
	}
	if thoughtsInContext != 0 {
		t.Errorf("expected 0 thoughts in LLM prompt context, got %d", thoughtsInContext)
	}

	// Verify thoughts are preserved in storage for the human
	path, _ := mgr.GetPath(currID)
	for _, n := range path {
		if n.Role == domain.RoleAssistant && n.Thought == "" {
			t.Errorf("expected storage node %s to retain thought", n.ID)
		}
	}

	// 5. Synthesize 5-turn Milestone Compaction
	mockProvider := &providers.MockLLMProvider{
		ResponseContent: "Milestone: George completed a 5-step exploration of README, storage, server, service, and map.",
	}

	superNode, err := mgr.CompactRangeWithDirective(context.Background(), mockProvider, turnIDs, "synthesize architectural chronicles")
	if err != nil {
		t.Fatalf("failed to compact 5-turn vector: %v", err)
	}

	expectedTrajectory := "🎯 Trajectory: 🔍📜 ➔ 🛠️💻 ➔ 🔒🛡️ ➔ 🧠📐 ➔ 🎨✨"
	if !strings.Contains(superNode.Content, expectedTrajectory) {
		t.Errorf("expected supernode to contain trajectory header %q, got:\n%s", expectedTrajectory, superNode.Content)
	}
	if superNode.ParentID != root.ID {
		t.Errorf("expected supernode to attach to root (%s), got %s", root.ID, superNode.ParentID)
	}
}

func TestBuildLLMContext_EphemeralToolCompaction(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})
	mgr.NumCtx = 131072 // 128k context (fillRatio < 0.60)

	root, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)

	// Turn 1: Assistant executes large read_file (e.g. ~4400 chars)
	tcs1 := []domain.ToolCall{
		{
			ID:   "call_read_old",
			Type: "function",
			Function: struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}{
				Name:      "read_file",
				Arguments: json.RawMessage(`{"path":"old.go"}`),
			},
		},
	}
	asst1, _ := mgr.CreateAssistantNode(root.ID, "Reading old file...", "Analyzing file", tcs1, false)
	_ = mgr.UpdateAssistantObservations(asst1.ID, "call_read_old", strings.Repeat("old file content line\n", 200))

	// Turn 2: Follow-up user turn
	user2, _ := mgr.CreateNode(asst1.ID, domain.RoleUser, "Now check recent.go", false)

	// Turn 3: Assistant executes recent read_file (distance = 1 from leaf)
	tcs3 := []domain.ToolCall{
		{
			ID:   "call_read_recent",
			Type: "function",
			Function: struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}{
				Name:      "read_file",
				Arguments: json.RawMessage(`{"path":"recent.go"}`),
			},
		},
	}
	asst3, _ := mgr.CreateAssistantNode(user2.ID, "Reading recent file...", "Inspecting recent", tcs3, false)
	recentContent := strings.Repeat("recent file content line\n", 100)
	_ = mgr.UpdateAssistantObservations(asst3.ID, "call_read_recent", recentContent)

	// Turn 4: User active leaf (distance = 0)
	user4, _ := mgr.CreateNode(asst3.ID, domain.RoleUser, "What is the summary?", false)

	// Build context from active leaf user4:
	// - asst1 is at distance = 3 (>= 1): should be compacted!
	// - asst3 is at distance = 1 (>= 1): should also be eagerly compacted at turn boundary!
	messages, err := mgr.BuildLLMContext(user4.ID, false)
	if err != nil {
		t.Fatalf("failed to build context: %v", err)
	}

	foundOld := false
	foundRecent := false
	for _, msg := range messages {
		if msg.Role == domain.RoleTool {
			if msg.ToolCallID == "call_read_old" {
				foundOld = true
				if !strings.Contains(msg.Content, "[Tool 'read_file' execution completed. Detailed results omitted. Total size:") {
					t.Errorf("expected old tool call at distance >= 1 to be compacted, got: %s", msg.Content)
				}
			}
			if msg.ToolCallID == "call_read_recent" {
				foundRecent = true
				if !strings.Contains(msg.Content, "[Tool 'read_file' execution completed. Detailed results omitted. Total size:") {
					t.Errorf("expected recent tool call at distance >= 1 to be eagerly compacted, got: %s", msg.Content)
				}
			}
		}
	}

	if !foundOld {
		t.Errorf("expected to find call_read_old tool message in context")
	}
	if !foundRecent {
		t.Errorf("expected to find call_read_recent tool message in context")
	}
}

func TestBuildLLMContext_IntraTurnRollingCompaction(t *testing.T) {
	buildFixture := func(numCtx int) (*Manager, *graph.Node) {
		mgr := NewManager(graph.NewGraph(), &MockStorage{})
		mgr.NumCtx = numCtx

		root, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)
		user, _ := mgr.CreateNode(root.ID, domain.RoleUser, "Analyze multiple files", false)

		// Single active turn with 4 sequential tool calls
		tcs := []domain.ToolCall{
			{
				ID:   "call_1",
				Type: "function",
				Function: struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				}{
					Name:      "read_file",
					Arguments: json.RawMessage(`{"path":"file1.go"}`),
				},
			},
			{
				ID:   "call_2",
				Type: "function",
				Function: struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				}{
					Name:      "read_file",
					Arguments: json.RawMessage(`{"path":"file2.go"}`),
				},
			},
			{
				ID:   "call_3",
				Type: "function",
				Function: struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				}{
					Name:      "read_file",
					Arguments: json.RawMessage(`{"path":"file3.go"}`),
				},
			},
			{
				ID:   "call_4",
				Type: "function",
				Function: struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				}{
					Name:      "read_file",
					Arguments: json.RawMessage(`{"path":"file4.go"}`),
				},
			},
		}

		asst, _ := mgr.CreateAssistantNode(user.ID, "Reading files...", "Scratchpad", tcs, false)
		_ = mgr.UpdateAssistantObservations(asst.ID, "call_1", strings.Repeat("file 1 content\n", 100))
		_ = mgr.UpdateAssistantObservations(asst.ID, "call_2", strings.Repeat("file 2 content\n", 100))
		_ = mgr.UpdateAssistantObservations(asst.ID, "call_3", strings.Repeat("file 3 content\n", 100))
		_ = mgr.UpdateAssistantObservations(asst.ID, "call_4", strings.Repeat("file 4 content\n", 100))
		return mgr, asst
	}

	collectObs := func(t *testing.T, mgr *Manager, leafID string) map[string]string {
		t.Helper()
		messages, err := mgr.BuildLLMContext(leafID, false)
		if err != nil {
			t.Fatalf("failed to build context: %v", err)
		}
		obsMap := make(map[string]string)
		for _, msg := range messages {
			if msg.Role == domain.RoleTool {
				obsMap[msg.ToolCallID] = msg.Content
			}
		}
		return obsMap
	}

	t.Run("under_normal_capacity_preserves_full_working_memory", func(t *testing.T) {
		mgr, asst := buildFixture(131072)
		obsMap := collectObs(t, mgr, asst.ID)

		for i := 1; i <= 4; i++ {
			id := fmt.Sprintf("call_%d", i)
			want := fmt.Sprintf("file %d content", i)
			if strings.Contains(obsMap[id], "Detailed results omitted") {
				t.Errorf("expected %s to remain uncompacted under normal capacity, got: %s", id, obsMap[id])
			}
			if !strings.Contains(obsMap[id], want) {
				t.Errorf("expected %s to retain full fidelity (%q), got: %s", id, want, obsMap[id])
			}
		}
	})

	t.Run("under_high_pressure_compacts_older_observations", func(t *testing.T) {
		mgr, asst := buildFixture(2000)
		obsMap := collectObs(t, mgr, asst.ID)

		// call_1 and call_2 (older than the last 2 calls) should be compacted!
		if !strings.Contains(obsMap["call_1"], "Detailed results omitted") {
			t.Errorf("expected call_1 to be compacted in rolling scratchpad under pressure, got: %s", obsMap["call_1"])
		}
		if !strings.Contains(obsMap["call_2"], "Detailed results omitted") {
			t.Errorf("expected call_2 to be compacted in rolling scratchpad under pressure, got: %s", obsMap["call_2"])
		}

		// call_3 and call_4 (most recent 2 calls) must retain full fidelity!
		if !strings.Contains(obsMap["call_3"], "file 3 content") {
			t.Errorf("expected call_3 to retain full fidelity, got: %s", obsMap["call_3"])
		}
		if !strings.Contains(obsMap["call_4"], "file 4 content") {
			t.Errorf("expected call_4 to retain full fidelity, got: %s", obsMap["call_4"])
		}
	})
}

func TestBuildLLMContext_PreservesPaginationBannerOnCompaction(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})
	mgr.NumCtx = 131072

	root, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)

	// Turn 1: Assistant executes read_file with pagination header
	tc1 := domain.ToolCall{
		ID:   "call_paged",
		Type: "function",
		Function: struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}{
			Name:      "read_file",
			Arguments: json.RawMessage(`{"path":"log.md"}`),
		},
	}
	asst1, _ := mgr.CreateAssistantNode(root.ID, "Reading log...", "Analyzing", []domain.ToolCall{tc1}, false)
	pagedResult := "[Lines 1-64 of 131 (Showing 7.9 KB) (Byte budget reached; 67 lines remaining. To read further, call read_file with path: \"log.md\", offset: 65)]\n\n" + strings.Repeat("log entry line...\n", 150)
	_ = mgr.UpdateAssistantObservations(asst1.ID, "call_paged", pagedResult)

	// Turn 2: User follow-up
	user2, _ := mgr.CreateNode(asst1.ID, domain.RoleUser, "Next step", false)

	// Turn 3: Assistant intermediate turn
	asst2, _ := mgr.CreateNode(user2.ID, domain.RoleAssistant, "Working on next step...", false)

	// Turn 4: User active leaf (distance of asst1 is >= 2)
	user4, _ := mgr.CreateNode(asst2.ID, domain.RoleUser, "What is the status?", false)

	messages, err := mgr.BuildLLMContext(user4.ID, false)
	if err != nil {
		t.Fatalf("failed to build context: %v", err)
	}

	foundPaged := false
	for _, msg := range messages {
		if msg.Role == domain.RoleTool && msg.ToolCallID == "call_paged" {
			foundPaged = true
			if !strings.Contains(msg.Content, "Lines 1-64 of 131") {
				t.Errorf("expected compacted observation to preserve pagination banner, got: %s", msg.Content)
			}
			if !strings.Contains(msg.Content, "offset: 65") {
				t.Errorf("expected compacted observation to preserve next offset directive, got: %s", msg.Content)
			}
			if !strings.Contains(msg.Content, "Detailed results omitted") {
				t.Errorf("expected compacted observation to omit detailed body, got: %s", msg.Content)
			}
		}
	}
	if !foundPaged {
		t.Errorf("expected to find call_paged tool message in context")
	}
}

func TestBuildLLMContext_PureRootAndUnbumperedUserTurns(t *testing.T) {
	storage := &MockStorage{}
	mgr := NewManager(graph.NewGraph(), storage)

	// 1. Genesis node: pure persona (ADR 003)
	rootPrompt := "You are George the Archivist, Lore-Warden of the Scriptorium."
	rootNode, err := mgr.CreateNode("", domain.RoleSystem, rootPrompt, false)
	if err != nil {
		t.Fatalf("failed to create root node: %v", err)
	}

	// Assert root node in storage is 100% pure persona with zero baked-in telemetry
	storedRoot, err := mgr.GetNode(rootNode.ID)
	if err != nil {
		t.Fatalf("failed to retrieve stored root node: %v", err)
	}
	if storedRoot.Content != rootPrompt {
		t.Fatalf("expected stored root to match pure prompt %q, got %q", rootPrompt, storedRoot.Content)
	}

	// 2. Multi-turn path: Turn 1 (User -> Assistant) -> Turn 2 (User active leaf)
	user1, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "Turn 1 prompt", false)
	asst1, _ := mgr.CreateNode(user1.ID, domain.RoleAssistant, "Turn 1 response", false)
	user2, _ := mgr.CreateNode(asst1.ID, domain.RoleUser, "Turn 2 active leaf prompt", false)

	messages, err := mgr.BuildLLMContext(user2.ID, false)
	if err != nil {
		t.Fatalf("failed to build context: %v", err)
	}

	// 3. Verify context structure (ADR 003 Refined: Zero Ventriloquism):
	// Message 0: Pure root persona
	if messages[0].Content != rootPrompt {
		t.Errorf("expected root message in context to be pure persona %q, got: %q", rootPrompt, messages[0].Content)
	}

	// Message 1 (Historical User Turn 1): 100% untouched human words
	if messages[1].Content != "Turn 1 prompt" {
		t.Errorf("expected historical user turn 1 to be pure prompt %q, got: %q", "Turn 1 prompt", messages[1].Content)
	}

	// Message 3 (Active Leaf User Turn 2): 100% untouched human words (no synthetic bumpers!)
	leafMsg := messages[len(messages)-1]
	if leafMsg.Role != domain.RoleUser {
		t.Fatalf("expected last message to be domain.RoleUser, got %s", leafMsg.Role)
	}
	if leafMsg.Content != "Turn 2 active leaf prompt" {
		t.Errorf("expected leaf user turn to remain un-bumpered %q, got: %q", "Turn 2 active leaf prompt", leafMsg.Content)
	}
}

func TestManager_DeriveSilentSignat(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})
	mgr.RegisterDefaultTools(".")

	makeTC := func(name string) domain.ToolCall {
		var tc domain.ToolCall
		tc.Function.Name = name
		return tc
	}

	// 1. Sensory tools -> 🔍📜
	sensoryNode, _ := mgr.CreateAssistantNode("root", "Reading file", "", []domain.ToolCall{
		makeTC("read_file"),
	}, false)
	if sensoryNode.Metadata["signat"] != "🔍📜" {
		t.Errorf("expected sensory tool to derive '🔍📜', got %q", sensoryNode.Metadata["signat"])
	}

	// 2. Mutate tools -> 🛠️💻
	mutateNode, _ := mgr.CreateAssistantNode("root", "Editing file", "", []domain.ToolCall{
		makeTC("edit_file"),
	}, false)
	if mutateNode.Metadata["signat"] != "🛠️💻" {
		t.Errorf("expected mutate tool to derive '🛠️💻', got %q", mutateNode.Metadata["signat"])
	}

	// 3. Execute tools -> 🧪⚡
	execNode, _ := mgr.CreateAssistantNode("root", "Running tests", "", []domain.ToolCall{
		makeTC("execute_command"),
	}, false)
	if execNode.Metadata["signat"] != "🧪⚡" {
		t.Errorf("expected execute tool to derive '🧪⚡', got %q", execNode.Metadata["signat"])
	}

	// 4. Pure reasoning / thought -> 🧠📐
	thoughtNode, _ := mgr.CreateAssistantNode("root", "Architectural decision", "Analyzing graph invariants", nil, false)
	if thoughtNode.Metadata["signat"] != "🧠📐" {
		t.Errorf("expected thought node to derive '🧠📐', got %q", thoughtNode.Metadata["signat"])
	}

	// 5. Pure dialogue -> 💬💭
	dialogueNode, _ := mgr.CreateAssistantNode("root", "Hello there!", "", nil, false)
	if dialogueNode.Metadata["signat"] != "💬💭" {
		t.Errorf("expected dialogue node to derive '💬💭', got %q", dialogueNode.Metadata["signat"])
	}

	// 6. Explicit model signat takes priority
	explicitNode, _ := mgr.CreateAssistantNode("root", "I found the lore. 🦉☕", "", []domain.ToolCall{
		makeTC("read_file"),
	}, false)
	if explicitNode.Metadata["signat"] != "🦉☕" {
		t.Errorf("expected explicit signat '🦉☕' to override silent derivation, got %q", explicitNode.Metadata["signat"])
	}
}

func TestBuildLLMContext_AmbientTelemetrySynthesis(t *testing.T) {
	storage := &MockStorage{}
	mgr := NewManager(graph.NewGraph(), storage)
	mgr.WorkspaceDir = "/Users/bart/Code/please"

	// 1. Setup multi-turn thread
	rootPrompt := "You are George the Archivist."
	rootNode, _ := mgr.CreateNode("", domain.RoleSystem, rootPrompt, false)
	user1, _ := mgr.CreateNode(rootNode.ID, domain.RoleUser, "Historical Turn 1", false)
	asst1, _ := mgr.CreateNode(user1.ID, domain.RoleAssistant, "Historical Assistant 1", false)
	user2, _ := mgr.CreateNode(asst1.ID, domain.RoleUser, "Active Leaf Turn 2", false)

	// Mode A: AmbientTelemetry = false (Default)
	mgr.AmbientTelemetry = false
	msgsClean, err := mgr.BuildLLMContext(user2.ID, false)
	if err != nil {
		t.Fatalf("failed to build clean context: %v", err)
	}
	if msgsClean[0].Content != rootPrompt {
		t.Errorf("expected clean root, got: %q", msgsClean[0].Content)
	}
	if msgsClean[1].Content != "Historical Turn 1" {
		t.Errorf("expected clean turn 1, got: %q", msgsClean[1].Content)
	}
	if msgsClean[len(msgsClean)-1].Content != "Active Leaf Turn 2" {
		t.Errorf("expected clean leaf, got: %q", msgsClean[len(msgsClean)-1].Content)
	}

	// Mode B: AmbientTelemetry = true (Opt-in)
	mgr.AmbientTelemetry = true
	mgr.SetClientContext(map[string]string{
		"active_file": "/Users/bart/Code/please/log.md",
		"cursor_line": "10",
	})

	msgsTelem, err := mgr.BuildLLMContext(user2.ID, false)
	if err != nil {
		t.Fatalf("failed to build telem context: %v", err)
	}

	// Check Genesis contract layering: contracts precede pure rootPrompt so persona has final salience
	if !strings.Contains(msgsTelem[0].Content, AmbientTelemetryContract) {
		t.Errorf("expected root to contain AmbientTelemetryContract, got: %q", msgsTelem[0].Content)
	}
	if !strings.HasSuffix(msgsTelem[0].Content, rootPrompt) {
		t.Errorf("expected root to end with pure rootPrompt for recency salience, got: %q", msgsTelem[0].Content)
	}

	// Check Historical Turn remains 100% sacred and un-bumpered
	if msgsTelem[1].Content != "Historical Turn 1" {
		t.Errorf("expected historical user turn 1 to remain pure, got: %q", msgsTelem[1].Content)
	}

	// Check Active Leaf has <ADDITIONAL_METADATA> followed by <USER_REQUEST>
	leafContent := msgsTelem[len(msgsTelem)-1].Content
	if !strings.HasSuffix(leafContent, "<USER_REQUEST>\nActive Leaf Turn 2\n</USER_REQUEST>") {
		t.Errorf("expected leaf to end with USER_REQUEST envelope, got: %q", leafContent)
	}
	if !strings.HasPrefix(leafContent, "<ADDITIONAL_METADATA>") {
		t.Errorf("expected leaf to start with ADDITIONAL_METADATA tag, got: %q", leafContent)
	}
	if !strings.Contains(leafContent, "cwd: /Users/bart/Code/please") {
		t.Errorf("expected leaf to contain cwd, got: %q", leafContent)
	}
	if !strings.Contains(leafContent, "active_file: /Users/bart/Code/please/log.md") {
		t.Errorf("expected leaf to contain active_file, got: %q", leafContent)
	}
	if !strings.Contains(leafContent, "cursor_line: 10") {
		t.Errorf("expected leaf to contain cursor_line, got: %q", leafContent)
	}

	// Verify intra-turn tool hop stability: when an in-flight Assistant node is created on Hop 1,
	// user2 (now distance == 1) must retain the exact same byte-for-byte telemetry envelope!
	tc := domain.ToolCall{ID: "call_hop1"}
	tc.Function.Name = "list_directory"
	asst2, _ := mgr.CreateAssistantNode(user2.ID, "", "Thinking...", []domain.ToolCall{tc}, false)
	_ = mgr.UpdateAssistantObservations(asst2.ID, "call_hop1", "README.md")

	msgsHop1, err := mgr.BuildLLMContext(asst2.ID, false)
	if err != nil {
		t.Fatalf("failed to build Hop 1 context: %v", err)
	}
	if msgsHop1[3].Content != leafContent {
		t.Errorf("expected active user turn telemetry to remain byte-for-byte identical on Hop 1!\nHop 0: %q\nHop 1: %q", leafContent, msgsHop1[3].Content)
	}

	// Check Storage Invariant: SQLite/MockStorage holds pure un-bumpered text
	storedNode, err := mgr.GetNode(user2.ID)
	if err != nil {
		t.Fatalf("failed to get stored node: %v", err)
	}
	if storedNode.Content != "Active Leaf Turn 2" {
		t.Errorf("expected stored node to be pure user text, got: %q", storedNode.Content)
	}

	// Mode C: Mid-Stream Toggle Test (Graceful Switch)
	// Toggle back to false mid-conversation
	mgr.AmbientTelemetry = false
	msgsToggledOff, err := mgr.BuildLLMContext(user2.ID, false)
	if err != nil {
		t.Fatalf("failed to build toggled context: %v", err)
	}
	if strings.Contains(msgsToggledOff[0].Content, AmbientTelemetryContract) {
		t.Errorf("expected Genesis contract to disappear after toggle off, got: %q", msgsToggledOff[0].Content)
	}
	if strings.Contains(msgsToggledOff[len(msgsToggledOff)-1].Content, "<USER_REQUEST>") {
		t.Errorf("expected leaf envelope to disappear after toggle off, got: %q", msgsToggledOff[len(msgsToggledOff)-1].Content)
	}
}

func TestBuildLLMContext_TrailingToolCallsWithoutSegments(t *testing.T) {
	storage := &MockStorage{}
	mgr := NewManager(graph.NewGraph(), storage)

	root, _ := mgr.CreateNode("", domain.RoleSystem, "You are an assistant.", false)
	user, _ := mgr.CreateNode(root.ID, domain.RoleUser, "Find the garden file", false)

	// Assistant turn initialized with 1 tool call
	tc1 := domain.ToolCall{ID: "call_1"}
	tc1.Function.Name = "list_directory"
	asst, _ := mgr.CreateAssistantNode(user.ID, "Listing directory", "", []domain.ToolCall{tc1}, false)
	_ = mgr.UpdateAssistantObservations(asst.ID, "call_1", "DigitalGarden.md")

	// Simulate follow-up tool call without updating segments metadata (the failure mode)
	tc2 := domain.ToolCall{ID: "call_2"}
	tc2.Function.Name = "read_file"
	asst.ToolCalls = append(asst.ToolCalls, tc2)
	_ = mgr.Storage.SaveNode(asst)
	_ = mgr.UpdateAssistantObservations(asst.ID, "call_2", "# The Digital Garden Content")

	messages, err := mgr.BuildLLMContext(asst.ID, false)
	if err != nil {
		t.Fatalf("failed to build context: %v", err)
	}

	// Verify both tool calls and both observations are emitted
	var toolMsgs []domain.Message
	for _, m := range messages {
		if m.Role == domain.RoleTool {
			toolMsgs = append(toolMsgs, m)
		}
	}

	if len(toolMsgs) != 2 {
		t.Fatalf("expected 2 tool observation messages emitted, got %d", len(toolMsgs))
	}
	if toolMsgs[0].ToolCallID != "call_1" || !strings.Contains(toolMsgs[0].Content, "DigitalGarden.md") {
		t.Errorf("expected first tool observation for call_1, got: %+v", toolMsgs[0])
	}
	if toolMsgs[1].ToolCallID != "call_2" || !strings.Contains(toolMsgs[1].Content, "Digital Garden Content") {
		t.Errorf("expected second tool observation for call_2, got: %+v", toolMsgs[1])
	}
}

func TestPruneBranch_SystemRootGuard(t *testing.T) {
	mgr := NewManager(graph.NewGraph(), &MockStorage{})

	root, err := mgr.CreateNode("", domain.RoleSystem, "You are a helpful assistant.", false)
	if err != nil {
		t.Fatalf("failed to create root node: %v", err)
	}

	err = mgr.PruneBranch(root.ID)
	if err == nil {
		t.Fatal("expected PruneBranch on system root to return error, but got nil")
	}

	if !strings.Contains(err.Error(), "cannot prune system root node") {
		t.Errorf("expected error to mention 'cannot prune system root node', got: %v", err)
	}
}

func TestPruneBranch_SessionProtectionGuard(t *testing.T) {
	storage := &MockStorage{
		Sessions: make(map[string]string),
	}
	mgr := NewManager(graph.NewGraph(), storage)

	root, _ := mgr.CreateNode("", domain.RoleSystem, "System root", false)
	userNode, _ := mgr.CreateNode(root.ID, domain.RoleUser, "Message", false)
	asstNode, _ := mgr.CreateNode(userNode.ID, domain.RoleAssistant, "Response", false)

	// Mark asstNode as head for active session "felicia"
	_ = storage.SaveSessionHead("felicia", asstNode.ID)

	// 1. Attempting to prune asstNode directly must fail
	err := mgr.PruneBranch(asstNode.ID)
	if err == nil {
		t.Fatal("expected error pruning active session head, got nil")
	}
	if !strings.Contains(err.Error(), "felicia") {
		t.Errorf("expected error to mention session 'felicia', got: %v", err)
	}

	// 2. Attempting to prune userNode (ancestor of felicia) must fail
	err = mgr.PruneBranch(userNode.ID)
	if err == nil {
		t.Fatal("expected error pruning ancestor of active session, got nil")
	}
	if !strings.Contains(err.Error(), "felicia") {
		t.Errorf("expected error to mention session 'felicia', got: %v", err)
	}

	// 3. Create a side branch with no sessions attached
	sideNode, _ := mgr.CreateNode(userNode.ID, domain.RoleUser, "Side branch", false)
	err = mgr.PruneBranch(sideNode.ID)
	if err != nil {
		t.Errorf("expected side branch without active session to be pruned cleanly, got err: %v", err)
	}
}

func TestCompactRange_SessionProtectionGuard(t *testing.T) {
	storage := &MockStorage{
		Sessions: make(map[string]string),
	}
	mgr := NewManager(graph.NewGraph(), storage)

	root, _ := mgr.CreateNode("", domain.RoleSystem, "System root", false)
	n1, _ := mgr.CreateNode(root.ID, domain.RoleUser, "Step 1", false)
	n2, _ := mgr.CreateNode(n1.ID, domain.RoleAssistant, "Step 2", false)
	n3, _ := mgr.CreateNode(n2.ID, domain.RoleUser, "Step 3", false)

	// Place session "experiment" head on intermediate node n2
	_ = storage.SaveSessionHead("experiment", n2.ID)

	provider := &providers.MockLLMProvider{
		ResponseContent: "Summary of steps",
	}

	// Compacting range [n1, n2, n3] includes intermediate node n2 which is an active session head
	_, err := mgr.CompactRangeWithDirective(context.Background(), provider, []string{n1.ID, n2.ID, n3.ID}, "")
	if err == nil {
		t.Fatal("expected error compacting range containing intermediate active session head, got nil")
	}
	if !strings.Contains(err.Error(), "experiment") {
		t.Errorf("expected error to mention session 'experiment', got: %v", err)
	}
}

func TestBuildLLMContext_MissingObservationDefensiveFallback(t *testing.T) {
	storage := &MockStorage{}
	mgr := NewManager(graph.NewGraph(), storage)

	root, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)
	user, _ := mgr.CreateNode(root.ID, domain.RoleUser, "List files please", false)

	// Simulate an assistant turn that executed a tool call, has 2 segments, but Observations is missing/empty
	tCalls := []domain.ToolCall{
		{
			ID:   "call_test_123",
			Type: "function",
			Function: struct {
				Name      string          `json:"name"`
				Arguments json.RawMessage `json:"arguments"`
			}{
				Name:      "list_files_recursive",
				Arguments: json.RawMessage(`{"path":"."}`),
			},
		},
	}
	asst, _ := mgr.CreateAssistantNode(user.ID, "", "Thinking...", tCalls, false)

	// Update segments to simulate depth=1 where the turn concluded
	type AssistantSegment struct {
		Content string `json:"content"`
		Thought string `json:"thought"`
	}
	segments := []AssistantSegment{
		{Content: "", Thought: "Thinking..."},
		{Content: "Here are the files", Thought: ""},
	}
	segBytes, _ := json.Marshal(segments)
	asst.Metadata["segments"] = string(segBytes)
	asst.Observations = nil // Force missing observations

	msgs, err := mgr.BuildLLMContext(asst.ID, false)
	if err != nil {
		t.Fatalf("BuildLLMContext failed: %v", err)
	}

	// Verify that the tool call message is followed by a tool response message, not back-to-back assistant messages
	foundToolCallIdx := -1
	for idx, m := range msgs {
		if len(m.ToolCalls) > 0 {
			foundToolCallIdx = idx
			break
		}
	}

	if foundToolCallIdx == -1 {
		t.Fatalf("expected tool call in messages")
	}

	if foundToolCallIdx+1 >= len(msgs) {
		t.Fatalf("expected message after tool call")
	}

	nextMsg := msgs[foundToolCallIdx+1]
	if nextMsg.Role != domain.RoleTool {
		t.Errorf("expected domain.RoleTool immediately after domain.RoleAssistant(tool_calls), got role: %s", nextMsg.Role)
	}
	if nextMsg.ToolCallID != "call_test_123" {
		t.Errorf("expected ToolCallID 'call_test_123', got: %s", nextMsg.ToolCallID)
	}
}

func TestManager_CloneWithWorkspace(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "vault.db")
	sqliteStorage, _ := storage.NewSQLiteStorage(dbPath, "")
	g := graph.NewGraph()
	primaryDir := filepath.Join(tmpDir, "primary")
	worktreeDir := filepath.Join(tmpDir, "worktree")
	_ = os.MkdirAll(primaryDir, 0755)
	_ = os.MkdirAll(worktreeDir, 0755)

	mgr := NewManager(g, sqliteStorage)
	mgr.RegisterDefaultTools(primaryDir)

	cloned := mgr.CloneWithWorkspace(worktreeDir, primaryDir)

	// Verify shared DAG and persistence
	if cloned.Graph != mgr.Graph {
		t.Errorf("expected cloned manager to share same Graph pointer")
	}
	if cloned.Storage != mgr.Storage {
		t.Errorf("expected cloned manager to share same Storage pointer")
	}
	if cloned.WorkspaceDir != worktreeDir {
		t.Errorf("expected cloned WorkspaceDir to be %s, got %s", worktreeDir, cloned.WorkspaceDir)
	}

	// Verify tool registry is distinct and properly scoped
	if cloned.Registry == mgr.Registry {
		t.Errorf("expected cloned manager to have distinct ToolRegistry")
	}

	// Execute write_file via cloned manager
	_, err := cloned.ExecuteToolCall(context.Background(), domain.ToolCall{
		ID: "call_clone_test",
		Function: struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}{
			Name:      "write_file",
			Arguments: []byte(`{"path": "hello.txt", "content": "from worktree"}`),
		},
	})
	if err != nil {
		t.Fatalf("write_file in cloned manager failed: %v", err)
	}

	// Verify file was written to worktreeDir and NOT primaryDir
	if _, err := os.Stat(filepath.Join(worktreeDir, "hello.txt")); err != nil {
		t.Errorf("expected hello.txt in worktreeDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(primaryDir, "hello.txt")); !os.IsNotExist(err) {
		t.Errorf("hello.txt leaked into primaryDir!")
	}
}

type MockMemoryStorage struct {
	MockStorage
	memories map[string]*storage.Memory
}

func (m *MockMemoryStorage) SaveMemory(mem *storage.Memory) error {
	if m.memories == nil {
		m.memories = make(map[string]*storage.Memory)
	}
	m.memories[mem.Key] = mem
	return nil
}

func (m *MockMemoryStorage) GetMemory(scope storage.MemoryScope, sessionID, key string) (*storage.Memory, error) {
	if m.memories == nil {
		return nil, nil
	}
	return m.memories[key], nil
}

func (m *MockMemoryStorage) QueryMemories(filter storage.MemoryFilter) ([]storage.Memory, error) {
	var result []storage.Memory
	for _, mem := range m.memories {
		if filter.Scope != "" && mem.Scope != filter.Scope {
			continue
		}
		if filter.Category != "" && mem.Category != filter.Category {
			continue
		}
		result = append(result, *mem)
	}
	return result, nil
}

func (m *MockMemoryStorage) DeleteMemory(scope storage.MemoryScope, sessionID, key string) error {
	if m.memories != nil {
		if _, ok := m.memories[key]; !ok {
			return storage.ErrMemoryNotFound
		}
		delete(m.memories, key)
		return nil
	}
	return storage.ErrMemoryNotFound
}

func (m *MockMemoryStorage) DiagnoseMemories(scope storage.MemoryScope, sessionID string) (*storage.MemoryDiagnostics, error) {
	diag := &storage.MemoryDiagnostics{
		TotalMemories: len(m.memories),
		ByScope:       make(map[storage.MemoryScope]int),
		ByCategory:    make(map[storage.MemoryCategory]int),
	}
	for _, mem := range m.memories {
		diag.ByScope[mem.Scope]++
		diag.ByCategory[mem.Category]++
		diag.MostAccessed = append(diag.MostAccessed, *mem)
		diag.StaleCandidates = append(diag.StaleCandidates, *mem)
	}
	return diag, nil
}

func TestBuildLLMContext_RecalledMemories(t *testing.T) {
	memStore := &MockMemoryStorage{
		memories: make(map[string]*storage.Memory),
	}
	_ = memStore.SaveMemory(&storage.Memory{
		Key:      "build_rule",
		Content:  "Always run make test before commit",
		Category: storage.CategoryConstraint,
		Scope:    storage.ScopeWorkspace,
	})
	_ = memStore.SaveMemory(&storage.Memory{
		Key:      "db_engine",
		Content:  "SQLite using modernc.org/sqlite",
		Category: storage.CategoryArchitecture,
		Scope:    storage.ScopeGlobal,
	})

	g := graph.NewGraph()
	rootNode := &graph.Node{
		ID:        "root",
		Role:      domain.RoleSystem,
		Content:   "Base System Prompt",
		Timestamp: time.Now(),
	}
	g.AddNode(rootNode)
	userNode := &graph.Node{
		ID:        "user-1",
		ParentID:  "root",
		Role:      domain.RoleUser,
		Content:   "Hello",
		Timestamp: time.Now().Add(time.Second),
	}
	g.AddNode(userNode)

	mgr := NewManager(g, memStore)
	messages, err := mgr.BuildLLMContext("user-1", false)
	if err != nil {
		t.Fatalf("unexpected error building context: %v", err)
	}

	if len(messages) != 2 {
		t.Fatalf("expected 2 messages, got %d", len(messages))
	}

	sysMsg := messages[0]
	if sysMsg.Role != domain.RoleSystem {
		t.Errorf("expected first message to be system, got %s", sysMsg.Role)
	}

	// Invariant check: Genesis node contains MemorySteeringContract and <RECALLED_MEMORIES>
	if !strings.Contains(sysMsg.Content, MemorySteeringContract) {
		t.Errorf("expected system prompt to contain MemorySteeringContract")
	}
	if !strings.Contains(sysMsg.Content, "<RECALLED_MEMORIES>") {
		t.Errorf("expected system prompt to contain <RECALLED_MEMORIES> block")
	}
	if !strings.Contains(sysMsg.Content, "build_rule") || !strings.Contains(sysMsg.Content, "Always run make test before commit") {
		t.Errorf("expected recalled memories to include build_rule invariant")
	}
	if !strings.Contains(sysMsg.Content, "db_engine") || !strings.Contains(sysMsg.Content, "SQLite using modernc.org/sqlite") {
		t.Errorf("expected recalled memories to include db_engine invariant")
	}

	// Without memories in store:
	emptyStore := &MockMemoryStorage{memories: make(map[string]*storage.Memory)}
	mgrEmpty := NewManager(g, emptyStore)
	messagesEmpty, err := mgrEmpty.BuildLLMContext("user-1", false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(messagesEmpty[0].Content, "<RECALLED_MEMORIES>") {
		t.Errorf("expected empty store not to emit <RECALLED_MEMORIES>")
	}
}

func TestParseCompactionOutput(t *testing.T) {
	t.Run("Standard dual yield output", func(t *testing.T) {
		raw := `SUMMARY:
We refactored the database schema to enable WAL mode and updated hermetic tests.

MEMORIES:
- key: sqlite_wal_mode | category: architecture | content: SQLite database uses WAL mode for concurrent reads.
- key: test_runner | category: workflow | content: Hermetic tests are run using make test.
- key: code_formatting | category: convention | content: Code must strictly pass gofumpt formatting.`

		summary, memories := parseCompactionOutput(raw, "node-xyz")
		if summary != "We refactored the database schema to enable WAL mode and updated hermetic tests." {
			t.Fatalf("unexpected summary: %q", summary)
		}
		if len(memories) != 3 {
			t.Fatalf("expected 3 memories, got %d", len(memories))
		}

		m1 := memories[0]
		if m1.Key != "sqlite_wal_mode" || m1.Category != storage.CategoryArchitecture || m1.Content != "SQLite database uses WAL mode for concurrent reads." {
			t.Errorf("unexpected m1: %+v", m1)
		}
		if m1.Scope != storage.ScopeWorkspace || m1.SourceNodeID != "node-xyz" || m1.Confidence != 0.9 {
			t.Errorf("unexpected m1 metadata: %+v", m1)
		}

		m2 := memories[1]
		if m2.Key != "test_runner" || m2.Category != storage.CategoryWorkflow || m2.Content != "Hermetic tests are run using make test." {
			t.Errorf("unexpected m2: %+v", m2)
		}

		m3 := memories[2]
		if m3.Key != "code_formatting" || m3.Category != storage.CategoryConstraint || m3.Content != "Code must strictly pass gofumpt formatting." {
			t.Errorf("unexpected m3: %+v", m3)
		}
	})

	t.Run("Markdown bolding and numbered bullets", func(t *testing.T) {
		raw := `**SUMMARY:**
Architectural decision made on session routing.

**MEMORIES:**
1. **key:** session_routing | **category:** architecture | **content:** Sessions are tracked by UUIDv7 heads.
2) **key:** editor_pref | **category:** preference | **content:** User prefers vim navigation.`

		summary, memories := parseCompactionOutput(raw, "source-node-1")
		if summary != "Architectural decision made on session routing." {
			t.Fatalf("unexpected summary: %q", summary)
		}
		if len(memories) != 2 {
			t.Fatalf("expected 2 memories, got %d", len(memories))
		}
		if memories[0].Key != "session_routing" || memories[0].Category != storage.CategoryArchitecture {
			t.Errorf("unexpected mem 0: %+v", memories[0])
		}
		if memories[1].Key != "editor_pref" || memories[1].Category != storage.CategoryPreference {
			t.Errorf("unexpected mem 1: %+v", memories[1])
		}
	})

	t.Run("Explicit none memories", func(t *testing.T) {
		raw := `SUMMARY:
Routine greeting and status check.

MEMORIES:
none`
		summary, memories := parseCompactionOutput(raw, "source-node-2")
		if summary != "Routine greeting and status check." {
			t.Fatalf("unexpected summary: %q", summary)
		}
		if len(memories) != 0 {
			t.Fatalf("expected 0 memories, got %d", len(memories))
		}
	})

	t.Run("Legacy plain text without headings", func(t *testing.T) {
		raw := "This is a plain narrative summary generated by a model without headers."
		summary, memories := parseCompactionOutput(raw, "source-node-3")
		if summary != raw {
			t.Fatalf("expected raw text as fallback summary, got: %q", summary)
		}
		if len(memories) != 0 {
			t.Fatalf("expected 0 memories, got %d", len(memories))
		}
	})
}

func TestCompactRangeWithDirective_MemoryHarvesting(t *testing.T) {
	memStore := &MockMemoryStorage{
		memories: make(map[string]*storage.Memory),
	}
	mgr := NewManager(graph.NewGraph(), memStore)

	root, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)
	user1, _ := mgr.CreateNode(root.ID, domain.RoleUser, "Let's adopt WAL mode for SQLite", false)
	asst1, _ := mgr.CreateAssistantNode(user1.ID, "Done, WAL mode active 🛠️💻", "Thinking...", nil, false)
	user2, _ := mgr.CreateNode(asst1.ID, domain.RoleUser, "Also we should enforce hermetic testing", false)
	asst2, _ := mgr.CreateAssistantNode(user2.ID, "Added hermetic test script 🧪⚡", "Thinking...", nil, false)

	mockProvider := &providers.MockLLMProvider{
		ResponseContent: `SUMMARY:
Configured SQLite WAL journal mode and created hermetic test suite.

MEMORIES:
- key: sqlite_wal | category: architecture | content: SQLite configured with WAL mode.
- key: hermetic_tests | category: workflow | content: Tests are hermetic and run via make test.`,
	}

	superNode, err := mgr.CompactRangeWithDirective(
		context.Background(),
		mockProvider,
		[]string{user1.ID, asst1.ID, user2.ID, asst2.ID},
		"focus on infrastructure",
	)
	if err != nil {
		t.Fatalf("unexpected error during compaction: %v", err)
	}

	// 1. Verify Supernode content contains trajectory and clean summary paragraph
	if !strings.Contains(superNode.Content, "🎯 Trajectory: 🛠️💻 ➔ 🧪⚡") {
		t.Errorf("expected trajectory header, got: %s", superNode.Content)
	}
	if !strings.Contains(superNode.Content, "Configured SQLite WAL journal mode and created hermetic test suite.") {
		t.Errorf("expected summary paragraph, got: %s", superNode.Content)
	}
	// Supernode content should NOT contain the raw MEMORIES block
	if strings.Contains(superNode.Content, "MEMORIES:") {
		t.Errorf("supernode content should not contain raw MEMORIES block: %s", superNode.Content)
	}

	// 2. Verify compaction did NOT auto-write memories into the store (pure DAG reduction)
	mem1, err := memStore.GetMemory(storage.ScopeWorkspace, "", "sqlite_wal")
	if err != nil {
		t.Fatalf("unexpected error querying memory store: %v", err)
	}
	if mem1 != nil {
		t.Errorf("expected compaction to not auto-write memories into store, but found: %+v", mem1)
	}
}

func TestCompactRangeWithDirective_LegacyFallback(t *testing.T) {
	memStore := &MockMemoryStorage{
		memories: make(map[string]*storage.Memory),
	}
	mgr := NewManager(graph.NewGraph(), memStore)

	root, _ := mgr.CreateNode("", domain.RoleSystem, "System prompt", false)
	user1, _ := mgr.CreateNode(root.ID, domain.RoleUser, "Chat turn 1", false)
	asst1, _ := mgr.CreateAssistantNode(user1.ID, "Response 1 💬💭", "", nil, false)

	mockProvider := &providers.MockLLMProvider{
		ResponseContent: "Legacy milestone summary without any sections.",
	}

	superNode, err := mgr.CompactRangeWithDirective(
		context.Background(),
		mockProvider,
		[]string{user1.ID, asst1.ID},
		"",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(superNode.Content, "Legacy milestone summary without any sections.") {
		t.Errorf("expected legacy summary in supernode content: %s", superNode.Content)
	}
	if count, ok := superNode.Metadata["memories_harvested"]; ok && count != "" && count != "0" {
		t.Errorf("expected no harvested memories metadata, got %q", count)
	}
	if len(memStore.memories) != 0 {
		t.Errorf("expected 0 memories in store, got %d", len(memStore.memories))
	}
}

func TestParseMemoryLine_NamespacedAndSnakeCase(t *testing.T) {
	cases := []struct {
		input       string
		expectedKey string
		expectedCat string
		expectedCnt string
	}{
		{
			input:       "- key: arch:storage:wal-mode | category: architecture | content: SQLite WAL mode is mandatory.",
			expectedKey: "arch:storage:wal-mode",
			expectedCat: "architecture",
			expectedCnt: "SQLite WAL mode is mandatory.",
		},
		{
			input:       "- key: constraint:hermetic-build | category: constraint | content: Zero CGo required.",
			expectedKey: "constraint:hermetic-build",
			expectedCat: "constraint",
			expectedCnt: "Zero CGo required.",
		},
		{
			input:       "- key: sqlite_wal | category: architecture | content: Fallback flat key.",
			expectedKey: "sqlite_wal",
			expectedCat: "architecture",
			expectedCnt: "Fallback flat key.",
		},
		{
			input:       "key: `arch:ops:gatekeeper` | category: **architecture** | content: \"Validation gate.\"",
			expectedKey: "arch:ops:gatekeeper",
			expectedCat: "architecture",
			expectedCnt: "Validation gate.",
		},
	}

	for _, tc := range cases {
		k, c, cnt := parseMemoryLine(tc.input)
		if k != tc.expectedKey {
			t.Errorf("input %q: expected key %q, got %q", tc.input, tc.expectedKey, k)
		}
		if c != tc.expectedCat {
			t.Errorf("input %q: expected category %q, got %q", tc.input, tc.expectedCat, c)
		}
		if cnt != tc.expectedCnt {
			t.Errorf("input %q: expected content %q, got %q", tc.input, tc.expectedCnt, cnt)
		}
	}
}
