package tools

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bartkleypas/please/internal/domain"
)

const (
	// EnvHarnessDepth tracks cross-process recursion depth when execute_command spawns child processes (ADR 023).
	EnvHarnessDepth = "PLEASE_HARNESS_DEPTH"
	// EnvParentSession records the active parent session ID to prevent child processes from hijacking its head.
	EnvParentSession = "PLEASE_PARENT_SESSION"
)

// ExecTools returns the host execution tools.
func ExecTools(workspaceDir string) []Tool {
	return []Tool{
		ExecuteCommandTool(workspaceDir),
	}
}

// DefaultAllowedCommands defines the baseline build and inspection utilities permitted under permissive shell execution.
// Under ADR 011, execute_command is only registered under permissive policy; strict and standard policies omit shell execution entirely.
// Dangerous interpreters (python3, node), network utilities (ssh, curl, wget), and destructive builtins (rm) are excluded from this baseline.
var DefaultAllowedCommands = []string{
	"git", "go", "swift", "make", "cargo", "npm", "ls", "grep", "cat", "echo", "find", "pwd", "date", "mkdir",
	"diff", "wc", "head", "tail", "touch", "blood",
}

const (
	// DefaultCommandTimeout is the deadline for fast inspection and utility commands.
	DefaultCommandTimeout = 30 * time.Second
	// SlowCommandTimeout is the deadline for build, test, and toolchain commands.
	SlowCommandTimeout = 180 * time.Second
)

// CommandTimeoutTiers maps allow-listed binaries to execution deadlines.
// Binaries omitted from this map inherit DefaultCommandTimeout.
var CommandTimeoutTiers = map[string]time.Duration{
	"git":   SlowCommandTimeout,
	"go":    SlowCommandTimeout,
	"swift": SlowCommandTimeout,
	"make":  SlowCommandTimeout,
	"cargo": SlowCommandTimeout,
	"blood": SlowCommandTimeout,
	"npm":   SlowCommandTimeout,
}

type pipelineSegment struct {
	EnvVars []string
	Binary  string
}

// isEnvAssignment reports whether token matches VAR=value (POSIX identifier followed by '=').
func isEnvAssignment(token string) (string, bool) {
	eqIdx := strings.IndexByte(token, '=')
	if eqIdx <= 0 {
		return "", false
	}
	name := token[:eqIdx]
	for i := 0; i < len(name); i++ {
		c := name[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return "", false
		}
		if !isLetter && !isDigit {
			return "", false
		}
	}
	return name, true
}

func isBlockedEnvAssignment(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	for _, prefix := range []string{"LD_", "DYLD_", "PLEASE_", "BASH_FUNC_"} {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	switch upper {
	case "PATH", "IFS", "ENV", "BASH_ENV", "CDPATH", "GLOBIGNORE",
		"SHELLOPTS", "BASHOPTS", "PROMPT_COMMAND", "PS4", "GCONV_PATH",
		"PYTHONPATH", "NODE_OPTIONS", "PERL5OPT", "RUBYOPT",
		"GIT_SSH_COMMAND", "GIT_EXEC_PATH", "GIT_EXTERNAL_DIFF",
		"EDITOR", "VISUAL":
		return true
	}
	return false
}

// parsePipelineSegments performs a conservative, quote-aware split of compound shell commands
// on unquoted separators (&&, ||, ;, |, \n), respecting single quotes, double quotes, and
// backslash escapes, and extracts leading inline VAR=val environment prefixes per segment.
func parsePipelineSegments(command string) ([]pipelineSegment, error) {
	var segments []pipelineSegment
	var words []string
	var cur strings.Builder
	inToken := false
	inSingle := false
	inDouble := false
	escaped := false

	flushToken := func() {
		if inToken {
			words = append(words, cur.String())
			cur.Reset()
			inToken = false
		}
	}

	flushSegment := func() error {
		flushToken()
		if len(words) == 0 {
			return nil
		}
		var envVars []string
		idx := 0
		for idx < len(words) {
			key, ok := isEnvAssignment(words[idx])
			if !ok {
				break
			}
			envVars = append(envVars, key)
			idx++
		}
		if idx >= len(words) {
			return NewRejectionError(
				"EMPTY_COMMAND",
				"invalid command: environment assignment without a command",
				"Provide an allow-listed command after inline VAR=val prefixes (e.g. CGO_ENABLED=0 go test ./...).",
				"execute_command", "help",
			)
		}
		segments = append(segments, pipelineSegment{
			EnvVars: envVars,
			Binary:  words[idx],
		})
		words = nil
		return nil
	}

	for i := 0; i < len(command); i++ {
		ch := command[i]

		if escaped {
			cur.WriteByte(ch)
			inToken = true
			escaped = false
			continue
		}

		if inSingle {
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
			inToken = true
			continue
		}

		if inDouble {
			if ch == '\\' {
				escaped = true
				inToken = true
				continue
			}
			if ch == '"' {
				inDouble = false
			} else {
				cur.WriteByte(ch)
			}
			inToken = true
			continue
		}

		switch ch {
		case '\\':
			escaped = true
			inToken = true
		case '\'':
			inSingle = true
			inToken = true
		case '"':
			inDouble = true
			inToken = true
		case ' ', '\t', '\r':
			flushToken()
		case ';', '\n':
			if err := flushSegment(); err != nil {
				return nil, err
			}
		case '|':
			if i+1 < len(command) && command[i+1] == '|' {
				i++
			}
			if err := flushSegment(); err != nil {
				return nil, err
			}
		case '&':
			if i+1 < len(command) && command[i+1] == '&' {
				i++
				if err := flushSegment(); err != nil {
					return nil, err
				}
			} else {
				cur.WriteByte(ch)
				inToken = true
			}
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}

	if inSingle || inDouble {
		return nil, NewRejectionError(
			"UNCLOSED_QUOTE",
			"syntax error: unclosed quote in command",
			"Balance all single (') and double (\") quotes in the shell command.",
			"execute_command", "help",
		)
	}
	if err := flushSegment(); err != nil {
		return nil, err
	}
	return segments, nil
}

// extractPipelineBinaries returns the leading binary token of each pipeline segment
// using quote-aware parsing and skipping safe inline VAR=val prefixes.
func extractPipelineBinaries(command string) []string {
	segments, err := parsePipelineSegments(command)
	if err != nil {
		return nil
	}
	binaries := make([]string, 0, len(segments))
	for _, seg := range segments {
		binaries = append(binaries, seg.Binary)
	}
	return binaries
}

// ResolveCommandTimeout returns the execution deadline for command based on the
// slowest binary tier present in its pipeline, defaulting to DefaultCommandTimeout.
func ResolveCommandTimeout(command string) time.Duration {
	timeout := DefaultCommandTimeout
	for _, rawBinary := range extractPipelineBinaries(command) {
		binary := filepath.Base(rawBinary)
		if tier, ok := CommandTimeoutTiers[binary]; ok && tier > timeout {
			timeout = tier
		}
	}
	return timeout
}

// sanitizeEnvironment strips sensitive API keys, encryption secrets, and auth tokens from subprocess environments.
func sanitizeEnvironment() []string {
	env := os.Environ()
	sanitized := make([]string, 0, len(env))
	sensitiveKeySubstrings := []string{"KEY", "SECRET", "TOKEN", "PASSWORD", "AUTH", "PLEASE"}

	for _, e := range env {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) == 0 {
			continue
		}
		keyUpper := strings.ToUpper(parts[0])

		// Always keep essential system environment variables
		if keyUpper == "PATH" || keyUpper == "HOME" || keyUpper == "USER" || keyUpper == "SHELL" || keyUpper == "LANG" || keyUpper == "TERM" || keyUpper == "TMPDIR" {
			sanitized = append(sanitized, e)
			continue
		}

		// Omit sensitive variables
		isSensitive := false
		for _, s := range sensitiveKeySubstrings {
			if strings.Contains(keyUpper, s) {
				isSensitive = true
				break
			}
		}

		if !isSensitive {
			sanitized = append(sanitized, e)
		}
	}
	return sanitized
}

// ParseAndValidatePipeline decomposes compound shell commands and verifies that every binary is permitted.
func ParseAndValidatePipeline(command string, allowedList []string) error {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return NewRejectionError(
			"EMPTY_COMMAND",
			"empty command",
			"Provide a non-empty shell command using an allow-listed binary, or call 'help' to inspect available native tools.",
			"help",
		)
	}

	// Permissive mode allows all commands if nil allowedList provided
	if allowedList == nil {
		return nil
	}

	// 1. Forbid dangerous subshell substitutions and privileged escalations
	if strings.Contains(trimmed, "$(") || strings.Contains(trimmed, "`") {
		return NewRejectionError(
			"SUBSHELL_PROHIBITED",
			"security error: subshell execution ($(...) or backticks) is prohibited in sandbox",
			"Avoid $(...) and backticks. Run commands as separate sequential steps, pipe with '|', or use native tools (read_file, grep_search, list_directory).",
			"read_file", "grep_search", "list_directory",
		)
	}
	if strings.Contains(trimmed, "<(") || strings.Contains(trimmed, ">(") {
		return NewRejectionError(
			"PROCESS_SUB_PROHIBITED",
			"security error: process substitution (<(...) or >(...)) is prohibited in sandbox",
			"Avoid <(...) and >(...). Pipe commands with '|' or compare files with 'diff' / native read_file.",
			"read_file", "diff",
		)
	}

	// 2. Quote-aware validation of inline VAR=val prefixes and every binary across pipeline separators
	segments, err := parsePipelineSegments(trimmed)
	if err != nil {
		return err
	}

	for _, seg := range segments {
		for _, envKey := range seg.EnvVars {
			if isBlockedEnvAssignment(envKey) {
				return NewRejectionError(
					"ENV_VAR_PROHIBITED",
					fmt.Sprintf("security error: overriding environment variable %q is prohibited in sandbox", envKey),
					fmt.Sprintf("Environment variable %q cannot be overridden (protects PATH, dynamic linker, shell hooks, and harness sentinels). Use safe non-privileged VAR=val prefixes or tool arguments like 'cwd'.", envKey),
					"execute_command", "help",
				)
			}
		}

		// Extract base name if full path is used (e.g. /usr/bin/git -> git)
		binary := filepath.Base(seg.Binary)

		// Disallow sudo explicitly
		if seg.Binary == "sudo" || binary == "sudo" {
			return NewRejectionError(
				"SUDO_PROHIBITED",
				"security error: sudo is strictly prohibited",
				"Run workspace-scoped commands without privilege escalation, or use native file tools (read_file, edit_file, write_file).",
				"read_file", "edit_file", "write_file",
			)
		}

		allowed := false
		for _, a := range allowedList {
			if binary == a {
				allowed = true
				break
			}
		}

		if !allowed {
			switch binary {
			case "cd":
				return NewRejectionError(
					"COMMAND_NOT_ALLOWED",
					"security error: shell builtin 'cd' is not allowed in execute_command",
					"Use the optional 'cwd' parameter on execute_command (relative to the workspace root) instead of chaining 'cd ... && ...'.",
					"execute_command", "list_directory",
				)
			case "please", "please-acp":
				return NewRejectionError(
					"COMMAND_NOT_ALLOWED",
					fmt.Sprintf("security error: command '%s' is not in the allow-list under active sandbox policy", binary),
					"Subprocess 'please' is blocked by ADR 023. Use native in-process tools instead: call 'help' for the full capability map, or use 'memory_recall', 'inspect_receipt', or 'spawn_subagent'.",
					"help", "memory_recall", "inspect_receipt", "spawn_subagent",
				)
			case "rm", "rmdir":
				return NewRejectionError(
					"COMMAND_NOT_ALLOWED",
					fmt.Sprintf("security error: command '%s' is not in the allow-list under active sandbox policy", binary),
					"Shell deletion is excluded from the allow-list. Use the native 'delete_file' tool for workspace files, or build-tool clean verbs (e.g. make/cargo/blood).",
					"delete_file", "list_directory", "help",
				)
			case "sed", "awk":
				return NewRejectionError(
					"COMMAND_NOT_ALLOWED",
					fmt.Sprintf("security error: command '%s' is not in the allow-list under active sandbox policy", binary),
					fmt.Sprintf("Command %q is excluded from the allow-list (bypasses workspace path quarantine on in-place edits). Use native 'edit_file' (regex/line-replace), 'grep_search', or 'read_file' instead.", binary),
					"edit_file", "grep_search", "read_file",
				)
			case "xargs":
				return NewRejectionError(
					"COMMAND_NOT_ALLOWED",
					"security error: command 'xargs' is not in the allow-list under active sandbox policy",
					"Command 'xargs' is blocked to preserve binary allow-list enforcement. Pipe directly into allow-listed commands or issue separate tool calls.",
					"help", "grep_search", "find",
				)
			case "env":
				return NewRejectionError(
					"COMMAND_NOT_ALLOWED",
					"security error: command 'env' is not in the allow-list under active sandbox policy",
					"Command 'env' is blocked to preserve binary allow-list enforcement. Pass safe inline VAR=val prefixes directly before an allow-listed command instead (e.g. CGO_ENABLED=0 go test ./...).",
					"execute_command", "help",
				)
			case "python", "python3", "node", "perl", "ruby", "sh", "bash", "zsh":
				return NewRejectionError(
					"COMMAND_NOT_ALLOWED",
					fmt.Sprintf("security error: command '%s' is not in the allow-list under active sandbox policy", binary),
					fmt.Sprintf("Interpreter/shell %q is blocked by ADR 011. Use native tools (read_file, edit_file, grep_search) or an allow-listed toolchain binary.", binary),
					"help", "read_file", "edit_file", "grep_search",
				)
			default:
				return NewRejectionError(
					"COMMAND_NOT_ALLOWED",
					fmt.Sprintf("security error: command '%s' is not in the allow-list under active sandbox policy", binary),
					fmt.Sprintf("Command %q is not allow-listed. Use native tools (read_file, grep_search, edit_file, write_file, list_directory, help) or an allowed binary: %s.", binary, strings.Join(allowedList, ", ")),
					"help", "read_file", "grep_search", "edit_file",
				)
			}
		}
	}

	return nil
}

// ExecuteCommandTool constructs the execute_command tool scoped to workspaceDir.
func ExecuteCommandTool(workspaceDir string, allowedList ...[]string) Tool {
	ws := workspaceDir
	if ws == "" {
		ws = "."
	}

	allowed := DefaultAllowedCommands
	if len(allowedList) > 0 {
		allowed = allowedList[0]
	}

	return Tool{
		Name:        "execute_command",
		Category:    domain.CategoryExecute,
		Description: "Execute a shell command and return the combined output",
		Interactive: true,
		Parameters: map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"command": map[string]interface{}{
					"type":        "string",
					"description": "The shell command to execute",
				},
				"cwd": map[string]interface{}{
					"type":        "string",
					"description": "Optional working directory relative to the workspace root (use this instead of 'cd')",
				},
			},
			"required": []string{"command"},
		},
		Function: func(ctx context.Context, args map[string]interface{}) (string, error) {
			command, err := getStringArg(args, "command")
			if err != nil {
				return "", err
			}

			if err := ParseAndValidatePipeline(command, allowed); err != nil {
				return "", err
			}

			absRoot, err := filepath.Abs(ws)
			if err != nil {
				absRoot, _ = filepath.Abs(".")
			}

			workDir := absRoot
			if rawCwd, ok := args["cwd"]; ok && rawCwd != nil {
				cwdStr, ok := rawCwd.(string)
				if !ok {
					return "", NewRejectionError(
						"INVALID_ARGS",
						"invalid 'cwd' argument: expected string",
						"Provide 'cwd' as a directory path string relative to the workspace root, or omit it to run in the workspace root.",
						"execute_command", "list_directory",
					)
				}
				cwdStr = strings.TrimSpace(cwdStr)
				if cwdStr != "" {
					safeCwd, err := ValidateSafePath(ws, cwdStr)
					if err != nil {
						return "", err
					}
					info, statErr := os.Stat(safeCwd)
					if statErr != nil {
						return "", NewRejectionError(
							"INVALID_CWD",
							fmt.Sprintf("working directory '%s' does not exist: %v", cwdStr, statErr),
							"Use 'list_directory' to inspect valid workspace directories before setting 'cwd'.",
							"list_directory", "execute_command",
						)
					}
					if !info.IsDir() {
						return "", NewRejectionError(
							"INVALID_CWD",
							fmt.Sprintf("working directory '%s' is not a directory", cwdStr),
							"Pass a directory path (not a file path) to 'cwd', or omit 'cwd' to run in the workspace root.",
							"list_directory", "execute_command",
						)
					}
					workDir = safeCwd
				}
			}

			timeout := ResolveCommandTimeout(command)
			execCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			cmd := exec.CommandContext(execCtx, "bash", "-c", command)
			cmd.Dir = workDir

			currentDepth := 0
			if rawDepth := strings.TrimSpace(os.Getenv(EnvHarnessDepth)); rawDepth != "" {
				if d, convErr := strconv.Atoi(rawDepth); convErr == nil && d >= 0 {
					currentDepth = d
				}
			}
			parentSession, _ := MemoryContextFromContext(ctx)
			if parentSession == "" {
				parentSession = strings.TrimSpace(os.Getenv(EnvParentSession))
			}
			if parentSession == "" {
				parentSession = "main"
			}

			cmd.Env = append(sanitizeEnvironment(),
				"PWD="+workDir,
				fmt.Sprintf("%s=%d", EnvHarnessDepth, currentDepth+1),
				fmt.Sprintf("%s=%s", EnvParentSession, parentSession),
			)

			output, err := cmd.CombinedOutput()

			const maxOutputBytes = 100 * 1024
			if len(output) > maxOutputBytes {
				output = append(output[:maxOutputBytes], []byte("\n\n[output truncated: exceeded 100KB limit]")...)
			}

			if err != nil {
				if execCtx.Err() == context.DeadlineExceeded {
					return string(output), fmt.Errorf("command execution timed out after %ds", int(timeout.Seconds()))
				}
				return string(output), fmt.Errorf("command failed: %w", err)
			}

			return string(output), nil
		},
	}
}
