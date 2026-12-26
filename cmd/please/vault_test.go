package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/engine"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/storage"
)

func TestDecryptSQLiteVault(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "vault_encrypted.db")
	key := "test-secret-key-12345"

	// 1. Create an encrypted SQLite vault
	store, err := storage.NewSQLiteStorage(dbPath, key)
	if err != nil {
		t.Fatalf("failed to create encrypted storage: %v", err)
	}

	node := &graph.Node{
		ID:        "node-001",
		Role:      domain.RoleAssistant,
		Content:   "Sensitive encrypted content",
		Thought:   "Sensitive thought process",
		Timestamp: time.Now(),
	}
	if err := store.SaveNode(node); err != nil {
		t.Fatalf("failed to save encrypted node: %v", err)
	}

	mem := &storage.Memory{
		ID:         "mem-001",
		Key:        "arch:test:secret",
		Content:    "Encrypted memory rule",
		Category:   storage.CategoryArchitecture,
		Scope:      storage.ScopeWorkspace,
		Confidence: 1.0,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	if err := store.SaveMemory(mem); err != nil {
		t.Fatalf("failed to save encrypted memory: %v", err)
	}

	blobPayload := "Full encrypted observation blob output line 1\nline 2"
	if err := store.SaveObservationBlob(&storage.ObservationBlob{
		ReceiptID: "obs_vaultdec",
		NodeID:    "node-001",
		CreatedAt: time.Now(),
		Tool:      "execute_command",
		Payload:   []byte(blobPayload),
	}); err != nil {
		t.Fatalf("failed to save encrypted observation blob: %v", err)
	}

	// Verify at least one row in SQLite starts with enc:v1:
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("failed to open raw sqlite: %v", err)
	}
	var rawContent string
	if err := db.QueryRow("SELECT content FROM nodes WHERE id = 'node-001';").Scan(&rawContent); err != nil {
		t.Fatalf("failed to query raw node: %v", err)
	}
	db.Close()

	if len(rawContent) < 7 || rawContent[:7] != "enc:v1:" {
		t.Fatalf("expected raw content to be encrypted (enc:v1:), got: %s", rawContent)
	}

	// 2. Decrypt using decryptSQLiteVault
	nodesDec, memsDec, err := decryptSQLiteVault(dbPath, key)
	if err != nil {
		t.Fatalf("failed to decrypt vault: %v", err)
	}
	if nodesDec != 1 {
		t.Errorf("expected 1 node decrypted, got %d", nodesDec)
	}
	if memsDec != 1 {
		t.Errorf("expected 1 memory decrypted, got %d", memsDec)
	}

	// 3. Verify content is now raw plaintext in raw SQLite
	db2, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("failed to reopen sqlite: %v", err)
	}
	defer db2.Close()

	var plainNodeContent, plainThought string
	if err := db2.QueryRow("SELECT content, thought FROM nodes WHERE id = 'node-001';").Scan(&plainNodeContent, &plainThought); err != nil {
		t.Fatalf("failed to query decrypted node: %v", err)
	}
	if plainNodeContent != "Sensitive encrypted content" {
		t.Errorf("expected plaintext node content, got: %s", plainNodeContent)
	}
	if plainThought != "Sensitive thought process" {
		t.Errorf("expected plaintext thought, got: %s", plainThought)
	}

	var plainMemContent string
	if err := db2.QueryRow("SELECT content FROM memories WHERE key = 'arch:test:secret';").Scan(&plainMemContent); err != nil {
		t.Fatalf("failed to query decrypted memory: %v", err)
	}
	if plainMemContent != "Encrypted memory rule" {
		t.Errorf("expected plaintext memory content, got: %s", plainMemContent)
	}

	// 4. Verify observation blob can now be read without an encryption key
	plainStore, err := storage.NewSQLiteStorage(dbPath, "")
	if err != nil {
		t.Fatalf("failed to open plaintext storage: %v", err)
	}
	decBlob, err := plainStore.GetObservationBlob("obs_vaultdec")
	if err != nil {
		t.Fatalf("expected decrypted observation blob to be readable with empty key, got: %v", err)
	}
	if string(decBlob.Payload) != blobPayload {
		t.Errorf("expected blob payload %q, got %q", blobPayload, string(decBlob.Payload))
	}
}

func TestVaultExportJSONL(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "export_vault.db")

	store, err := storage.NewSQLiteStorage(dbPath, "")
	if err != nil {
		t.Fatalf("failed to create sqlite storage: %v", err)
	}
	defer store.Close()

	base := time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC)
	root := &graph.Node{ID: "0001-root", Role: domain.RoleSystem, Content: "System", Timestamp: base}
	user := &graph.Node{ID: "0002-user", ParentID: "0001-root", Role: domain.RoleUser, Content: "Hi", Timestamp: base.Add(time.Second)}
	asst := &graph.Node{ID: "0003-asst", ParentID: "0002-user", Role: domain.RoleAssistant, Content: "Hello", Timestamp: base.Add(2 * time.Second)}
	engine.StampNodeProvenance(asst, engine.TurnProvenance{
		HarnessVersion:   "v0.3.3",
		GitSHA:           "abc123456789",
		TimestampUTC:     base.Add(2 * time.Second).Format(time.RFC3339),
		Model:            "gemma4:26b",
		SandboxPolicy:    "standard",
		ContextShaper:    "sigmoid",
		SystemPrefixHash: "deadbeef00112233",
		PromptHash:       "cafebabe44556677",
		MessageCount:     3,
		PromptChars:      42,
	})

	for _, n := range []*graph.Node{root, user, asst} {
		if err := store.SaveNode(n); err != nil {
			t.Fatalf("SaveNode(%s) failed: %v", n.ID, err)
		}
	}
	if err := store.SaveSessionHead("main", "0003-asst"); err != nil {
		t.Fatalf("SaveSessionHead failed: %v", err)
	}

	var buf bytes.Buffer
	if err := exportVaultJSONL(dbPath, "", "main", &buf); err != nil {
		t.Fatalf("exportVaultJSONL failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 JSONL lines, got %d:\n%s", len(lines), buf.String())
	}

	var last vaultExportRecord
	if err := json.Unmarshal([]byte(lines[2]), &last); err != nil {
		t.Fatalf("failed to parse exported JSONL line: %v", err)
	}
	if last.ID != "0003-asst" || last.Provenance == nil {
		t.Fatalf("expected assistant record with provenance, got: %+v", last)
	}
	if last.Provenance.SystemPrefixHash != "deadbeef00112233" || last.Provenance.Model != "gemma4:26b" {
		t.Errorf("unexpected exported provenance: %+v", last.Provenance)
	}
}
