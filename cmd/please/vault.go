package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/engine"
	"github.com/bartkleypas/please/internal/graph"
	"github.com/bartkleypas/please/internal/storage"
	"github.com/bartkleypas/please/internal/worktree"
	_ "modernc.org/sqlite"
)

func runVault(args []string) {
	if len(args) == 0 {
		printVaultUsage()
		os.Exit(1)
	}

	switch args[0] {
	case "decrypt":
		runVaultDecrypt(args[1:])
	case "clean":
		runVaultClean(args[1:])
	case "export":
		runVaultExport(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "Unknown vault command: %q\n", args[0])
		printVaultUsage()
		os.Exit(1)
	}
}

func printVaultUsage() {
	fmt.Println("Usage: please vault <command> [options]")
	fmt.Println("\nCommands:")
	fmt.Println("  decrypt   Decrypt all encrypted records in a SQLite vault")
	fmt.Println("  clean     Remove orphaned observations and reclaim vault space")
	fmt.Println("  export    Export flat JSONL trace records (with ADR-0004 provenance) for jq inspection")
	fmt.Println("\nOptions for decrypt:")
	fmt.Println("  -v, --vault string    Path to vault database (defaults to active workspace or global vault)")
	fmt.Println("  -o, --out string      Path to output decrypted database (default: decrypt in-place with .bak)")
	fmt.Println("  -k, --key string      Encryption key (default: from global ~/.please/config.json or env)")
	fmt.Println("  -c, --config string   Path to custom config.json")
	fmt.Println("\nOptions for clean:")
	fmt.Println("  -v, --vault string    Path to vault database (defaults to active workspace or global vault)")
	fmt.Println("\nOptions for export:")
	fmt.Println("  -v, --vault string    Path to vault database (defaults to active workspace or global vault)")
	fmt.Println("  -c, --config string   Path to custom config.json")
	fmt.Println("  -s, --session string  Optional session name to export only that branch's lineage")
	fmt.Println("  -o, --out string      Output file path (default: stdout)")
}

func runVaultDecrypt(args []string) {
	fs := flag.NewFlagSet("please vault decrypt", flag.ExitOnError)
	vaultPath := fs.String("vault", "", "Path to the vault database file")
	fs.StringVar(vaultPath, "v", "", "Path to the vault database file (shorthand)")

	outPath := fs.String("out", "", "Output path for decrypted vault (default: in-place)")
	fs.StringVar(outPath, "o", "", "Output path for decrypted vault (shorthand)")

	keyFlag := fs.String("key", "", "Encryption key to use for decryption")
	fs.StringVar(keyFlag, "k", "", "Encryption key (shorthand)")

	configPath := fs.String("config", "", "Custom config file path")
	fs.StringVar(configPath, "c", "", "Custom config file path (shorthand)")

	_ = fs.Parse(args)

	// 1. Resolve Vault Path
	targetVault := *vaultPath
	if targetVault == "" {
		if wsDir, ok := config.GetWorkspacePleaseDir(); ok {
			candidate := filepath.Join(wsDir, "vault.db")
			if _, err := os.Stat(candidate); err == nil {
				targetVault = candidate
			}
		}
		if targetVault == "" {
			if globalDir, err := config.GetGlobalPleaseDir(); err == nil {
				candidate := filepath.Join(globalDir, "vault.db")
				if _, err := os.Stat(candidate); err == nil {
					targetVault = candidate
				}
			}
		}
	}

	if targetVault == "" {
		fmt.Fprintf(os.Stderr, "Error: no vault database found. Specify one with -v <path>\n")
		os.Exit(1)
	}

	absVault, err := filepath.Abs(targetVault)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error resolving vault path: %v\n", err)
		os.Exit(1)
	}

	if _, err := os.Stat(absVault); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "Error: vault file not found: %s\n", absVault)
		os.Exit(1)
	}

	// 2. Resolve Encryption Key
	key := resolveVaultKey(*keyFlag, *configPath)
	if key == "" {
		fmt.Fprintf(os.Stderr, "Error: no encryption key found. Specify one with -k <key>, via PLEASE_ENCRYPTION_KEY, or in ~/.please/config.json\n")
		os.Exit(1)
	}

	// 3. Determine Output Destination & Backup
	destFile := absVault
	backupCreated := ""

	if *outPath != "" {
		absOut, err := filepath.Abs(*outPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error resolving output path: %v\n", err)
			os.Exit(1)
		}
		if absOut != absVault {
			destFile = absOut
			if err := copyFile(absVault, destFile); err != nil {
				fmt.Fprintf(os.Stderr, "Error copying vault to %s: %v\n", destFile, err)
				os.Exit(1)
			}
		}
	}

	// If in-place decryption, create backup
	if destFile == absVault {
		backupPath := absVault + ".bak"
		if err := copyFile(absVault, backupPath); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: failed to create backup at %s: %v\n", backupPath, err)
		} else {
			backupCreated = backupPath
		}
	}

	// 4. Perform In-Place Decryption
	nodesDecrypted, memsDecrypted, err := decryptSQLiteVault(destFile, key)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Decryption error: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("🔓 Vault Decryption Complete!")
	fmt.Printf("   Database:           %s\n", destFile)
	if backupCreated != "" {
		fmt.Printf("   Backup Saved:       %s\n", backupCreated)
	}
	fmt.Printf("   Nodes Decrypted:    %d\n", nodesDecrypted)
	fmt.Printf("   Memories Decrypted: %d\n", memsDecrypted)
}

func resolveVaultKey(explicitKey, customConfig string) string {
	if explicitKey != "" {
		return explicitKey
	}
	if envKey := os.Getenv("PLEASE_ENCRYPTION_KEY"); envKey != "" {
		return envKey
	}
	if customConfig != "" {
		if cfg, err := config.LoadConfigFile(customConfig); err == nil && cfg.Server != nil && cfg.Server.EncryptionKey != "" {
			return cfg.Server.EncryptionKey
		}
	}
	// Check user global config directly
	if home, err := os.UserHomeDir(); err == nil {
		globalPath := filepath.Join(home, ".please", "config.json")
		if cfg, err := config.LoadConfigFile(globalPath); err == nil && cfg.Server != nil && cfg.Server.EncryptionKey != "" {
			return cfg.Server.EncryptionKey
		}
	}
	// Check default LoadConfig cascade
	if cfg, err := config.LoadConfig(); err == nil && cfg.Server != nil && cfg.Server.EncryptionKey != "" {
		return cfg.Server.EncryptionKey
	}
	return ""
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Sync()
}

func decryptSQLiteVault(dbPath string, key string) (int, int, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return 0, 0, fmt.Errorf("failed to open database: %w", err)
	}
	defer db.Close()

	// Ensure WAL doesn't block updates
	_, _ = db.Exec("PRAGMA journal_mode = WAL;")
	_, _ = db.Exec("PRAGMA busy_timeout = 5000;")

	tx, err := db.Begin()
	if err != nil {
		return 0, 0, fmt.Errorf("failed to start transaction: %w", err)
	}
	defer tx.Rollback()

	// 1. Decrypt Nodes
	nodeRows, err := tx.Query("SELECT id, content, thought, tool_calls, observations, images FROM nodes;")
	if err != nil {
		return 0, 0, fmt.Errorf("failed to query nodes: %w", err)
	}

	type nodeUpdate struct {
		id           string
		content      string
		thought      sql.NullString
		toolCalls    sql.NullString
		observations sql.NullString
		images       sql.NullString
	}

	var updates []nodeUpdate

	for nodeRows.Next() {
		var id, content string
		var thought, toolCalls, observations, images sql.NullString
		if err := nodeRows.Scan(&id, &content, &thought, &toolCalls, &observations, &images); err != nil {
			nodeRows.Close()
			return 0, 0, fmt.Errorf("failed to scan node: %w", err)
		}

		changed := false

		decContent, err := storage.DecryptField(content, key)
		if err != nil {
			nodeRows.Close()
			return 0, 0, fmt.Errorf("failed to decrypt node %s content: %w", id, err)
		}
		if decContent != content {
			content = decContent
			changed = true
		}

		if thought.Valid && strings.HasPrefix(thought.String, "enc:v1:") {
			decThought, err := storage.DecryptField(thought.String, key)
			if err != nil {
				nodeRows.Close()
				return 0, 0, fmt.Errorf("failed to decrypt node %s thought: %w", id, err)
			}
			thought.String = decThought
			changed = true
		}

		if toolCalls.Valid && strings.HasPrefix(toolCalls.String, "enc:v1:") {
			decToolCalls, err := storage.DecryptField(toolCalls.String, key)
			if err != nil {
				nodeRows.Close()
				return 0, 0, fmt.Errorf("failed to decrypt node %s tool_calls: %w", id, err)
			}
			toolCalls.String = decToolCalls
			changed = true
		}

		if observations.Valid && strings.HasPrefix(observations.String, "enc:v1:") {
			decObs, err := storage.DecryptField(observations.String, key)
			if err != nil {
				nodeRows.Close()
				return 0, 0, fmt.Errorf("failed to decrypt node %s observations: %w", id, err)
			}
			observations.String = decObs
			changed = true
		}

		if images.Valid && strings.HasPrefix(images.String, "enc:v1:") {
			decImages, err := storage.DecryptField(images.String, key)
			if err != nil {
				nodeRows.Close()
				return 0, 0, fmt.Errorf("failed to decrypt node %s images: %w", id, err)
			}
			images.String = decImages
			changed = true
		}

		if changed {
			updates = append(updates, nodeUpdate{
				id:           id,
				content:      content,
				thought:      thought,
				toolCalls:    toolCalls,
				observations: observations,
				images:       images,
			})
		}
	}
	if err := nodeRows.Err(); err != nil {
		nodeRows.Close()
		return 0, 0, fmt.Errorf("error iterating node rows: %w", err)
	}
	nodeRows.Close()

	stmt, err := tx.Prepare("UPDATE nodes SET content = ?, thought = ?, tool_calls = ?, observations = ?, images = ? WHERE id = ?;")
	if err != nil {
		return 0, 0, fmt.Errorf("failed to prepare node update statement: %w", err)
	}
	defer stmt.Close()

	for _, u := range updates {
		if _, err := stmt.Exec(u.content, u.thought, u.toolCalls, u.observations, u.images, u.id); err != nil {
			return 0, 0, fmt.Errorf("failed to update node %s: %w", u.id, err)
		}
	}

	// 2. Decrypt Memories
	memUpdates := make(map[string]string)
	memRows, err := tx.Query("SELECT id, content FROM memories WHERE content LIKE 'enc:v1:%';")
	if err == nil {
		for memRows.Next() {
			var id, encContent string
			if err := memRows.Scan(&id, &encContent); err != nil {
				memRows.Close()
				return len(updates), 0, fmt.Errorf("failed to scan memory: %w", err)
			}
			decContent, err := storage.DecryptField(encContent, key)
			if err != nil {
				memRows.Close()
				return len(updates), 0, fmt.Errorf("failed to decrypt memory %s: %w", id, err)
			}
			memUpdates[id] = decContent
		}
		if err := memRows.Err(); err != nil {
			memRows.Close()
			return len(updates), 0, fmt.Errorf("error iterating memory rows: %w", err)
		}
		memRows.Close()

		if len(memUpdates) > 0 {
			memStmt, err := tx.Prepare("UPDATE memories SET content = ? WHERE id = ?;")
			if err != nil {
				return len(updates), 0, fmt.Errorf("failed to prepare memory update statement: %w", err)
			}
			defer memStmt.Close()

			for id, dec := range memUpdates {
				if _, err := memStmt.Exec(dec, id); err != nil {
					return len(updates), 0, fmt.Errorf("failed to update memory %s: %w", id, err)
				}
			}
		}
	}

	// 3. Decrypt Observation Blobs
	blobUpdates := make(map[string][]byte)
	blobRows, err := tx.Query("SELECT receipt_id, payload FROM observation_blobs;")
	if err == nil {
		for blobRows.Next() {
			var rID string
			var rawPayload []byte
			if err := blobRows.Scan(&rID, &rawPayload); err != nil {
				blobRows.Close()
				return len(updates), len(memUpdates), fmt.Errorf("failed to scan observation blob: %w", err)
			}
			if strings.HasPrefix(string(rawPayload), "enc:v1:") {
				dec, err := storage.DecryptField(string(rawPayload), key)
				if err != nil {
					blobRows.Close()
					return len(updates), len(memUpdates), fmt.Errorf("failed to decrypt observation blob %s: %w", rID, err)
				}
				blobUpdates[rID] = []byte(dec)
			}
		}
		if err := blobRows.Err(); err != nil {
			blobRows.Close()
			return len(updates), len(memUpdates), fmt.Errorf("error iterating observation blob rows: %w", err)
		}
		blobRows.Close()

		if len(blobUpdates) > 0 {
			blobStmt, err := tx.Prepare("UPDATE observation_blobs SET payload = ? WHERE receipt_id = ?;")
			if err != nil {
				return len(updates), len(memUpdates), fmt.Errorf("failed to prepare blob update statement: %w", err)
			}
			defer blobStmt.Close()

			for rID, decBytes := range blobUpdates {
				if _, err := blobStmt.Exec(decBytes, rID); err != nil {
					return len(updates), len(memUpdates), fmt.Errorf("failed to update observation blob %s: %w", rID, err)
				}
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("failed to commit decryption transaction: %w", err)
	}

	// Force checkpoint WAL back to the main DB file
	_, _ = db.Exec("PRAGMA wal_checkpoint(TRUNCATE);")

	return len(updates), len(memUpdates), nil
}
func runVaultClean(args []string) {
	fs := flag.NewFlagSet("please vault clean", flag.ExitOnError)
	vaultPath := fs.String("vault", "", "Path to the vault database file")
	fs.StringVar(vaultPath, "v", "", "Path to the vault database file (shorthand)")
	_ = fs.Parse(args)

	// 1. Resolve Vault Path
	targetVault := *vaultPath
	if targetVault == "" {
		if wsDir, ok := config.GetWorkspacePleaseDir(); ok {
			candidate := filepath.Join(wsDir, "vault.db")
			if _, err := os.Stat(candidate); err == nil {
				targetVault = candidate
			}
		}
		if targetVault == "" {
			if globalDir, err := config.GetGlobalPleaseDir(); err == nil {
				candidate := filepath.Join(globalDir, "vault.db")
				if _, err := os.Stat(candidate); err == nil {
					targetVault = candidate
				}
			}
		}
	}

	if targetVault == "" {
		fmt.Fprintf(os.Stderr, "Error: no vault database found. Specify one with -v <path>\n")
		os.Exit(1)
	}

	absVault, err := filepath.Abs(targetVault)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error resolving vault path: %v\n", err)
		os.Exit(1)
	}

	if _, err := os.Stat(absVault); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "Error: vault file not found: %s\n", absVault)
		os.Exit(1)
	}

	// 2. Perform Clean
	storage, err := storage.NewSQLiteStorage(absVault, "") // Key not needed for vacuum/clean
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening vault: %v\n", err)
		os.Exit(1)
	}

	deleted, err := storage.CleanObservations()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Clean error: %v\n", err)
		os.Exit(1)
	}

	sessions, _ := storage.ListSessions()
	activeMap := make(map[string]bool, len(sessions))
	for sID := range sessions {
		activeMap[sID] = true
	}

	cfgDir, _ := config.GetConfigDir()
	wtMgr := worktree.NewManager(cfgDir, ".")
	cleanedBranches, _ := wtMgr.CleanOrphanedSubsessions(activeMap)

	fmt.Printf("🧹 Vault Cleaned! Removed %d orphaned observations and reclaimed space.\n", deleted)
	if len(cleanedBranches) > 0 {
		fmt.Printf("🌿 Pruned %d orphaned subsession branch(es).\n", len(cleanedBranches))
	}
}

type vaultExportRecord struct {
	ID           string                 `json:"id"`
	ParentID     string                 `json:"parent_id,omitempty"`
	Role         string                 `json:"role"`
	TimestampUTC string                 `json:"timestamp_utc"`
	ContentChars int                    `json:"content_chars"`
	ThoughtChars int                    `json:"thought_chars,omitempty"`
	ToolCalls    []string               `json:"tool_calls,omitempty"`
	Observations int                    `json:"observations,omitempty"`
	Provenance   *engine.TurnProvenance `json:"provenance,omitempty"`
}

func runVaultExport(args []string) {
	fs := flag.NewFlagSet("please vault export", flag.ExitOnError)
	vaultPath := fs.String("vault", "", "Path to the vault database file")
	fs.StringVar(vaultPath, "v", "", "Path to the vault database file (shorthand)")
	configPath := fs.String("config", "", "Custom config file path")
	fs.StringVar(configPath, "c", "", "Custom config file path (shorthand)")
	sessionName := fs.String("session", "", "Optional session name to export only that branch's lineage")
	fs.StringVar(sessionName, "s", "", "Optional session name (shorthand)")
	outPath := fs.String("out", "", "Output JSONL file path (default: stdout)")
	fs.StringVar(outPath, "o", "", "Output JSONL file path (shorthand)")

	_ = fs.Parse(args)

	var out io.Writer = os.Stdout
	if *outPath != "" {
		f, err := os.Create(*outPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error creating output file %q: %v\n", *outPath, err)
			os.Exit(1)
		}
		defer f.Close()
		out = f
	}

	if err := exportVaultJSONL(*vaultPath, *configPath, *sessionName, out); err != nil {
		fmt.Fprintf(os.Stderr, "Export error: %v\n", err)
		os.Exit(1)
	}
}

func exportVaultJSONL(vaultPath, configPath, sessionFilter string, out io.Writer) error {
	mgr, _, err := setupDiagnosticsManager(vaultPath, configPath)
	if err != nil {
		return err
	}

	var nodes []*graph.Node
	if strings.TrimSpace(sessionFilter) != "" {
		headID, err := mgr.Storage.GetSessionHead(sessionFilter)
		if err != nil || headID == "" {
			return fmt.Errorf("session %q not found in vault", sessionFilter)
		}
		path, err := mgr.Graph.GetPath(headID)
		if err != nil {
			return fmt.Errorf("failed to resolve lineage for session %q: %w", sessionFilter, err)
		}
		nodes = path
	} else {
		all := mgr.Graph.GetAllNodes()
		for _, n := range all {
			if n.Deleted {
				continue
			}
			nodes = append(nodes, n)
		}
		sort.Slice(nodes, func(i, j int) bool {
			if !nodes[i].Timestamp.Equal(nodes[j].Timestamp) {
				return nodes[i].Timestamp.Before(nodes[j].Timestamp)
			}
			return nodes[i].ID < nodes[j].ID
		})
	}

	enc := json.NewEncoder(out)
	for _, n := range nodes {
		var toolNames []string
		for _, tc := range n.ToolCalls {
			toolNames = append(toolNames, tc.Function.Name)
		}
		prov, _ := engine.ParseTurnProvenance(n)
		rec := vaultExportRecord{
			ID:           n.ID,
			ParentID:     n.ParentID,
			Role:         string(n.Role),
			TimestampUTC: n.Timestamp.UTC().Format(time.RFC3339),
			ContentChars: len(n.Content),
			ThoughtChars: len(n.Thought),
			ToolCalls:    toolNames,
			Observations: len(n.Observations),
			Provenance:   prov,
		}
		if err := enc.Encode(rec); err != nil {
			return fmt.Errorf("failed to encode node %s: %w", n.ID, err)
		}
	}
	return nil
}
