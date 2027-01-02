package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/bartkleypas/please/internal/lang"
)

type evalJSONOutput struct {
	OK      bool     `json:"ok"`
	Value   string   `json:"value,omitempty"`
	Hash    string   `json:"hash,omitempty"`
	Error   string   `json:"error,omitempty"`
	Stack   []string `json:"stack,omitempty"`
}

func runEval(args []string) {
	if code := execEval(args, os.Stdin, os.Stdout, os.Stderr); code != 0 {
		os.Exit(code)
	}
}

func execEval(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("please eval", flag.ContinueOnError)
	fs.SetOutput(stderr)

	filePath := fs.String("file", "", "Path to an S-expression file to parse/evaluate")
	fs.StringVar(filePath, "f", "", "Path to an S-expression file (shorthand)")
	pretty := fs.Bool("pretty", false, "Pretty-print output with 2-space indentation")
	hashOnly := fs.Bool("hash", false, "Print the canonical SHA-256 AST hash without evaluating")
	jsonOutput := fs.Bool("json", false, "Emit structured JSON output")
	maxSteps := fs.Int("max-steps", 0, "Override evaluation step budget (0 = default)")
	maxDepth := fs.Int("max-depth", 0, "Override maximum call depth (0 = default)")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	var fileSrc, inlineSrc string
	if *filePath != "" {
		raw, err := os.ReadFile(*filePath)
		if err != nil {
			return writeEvalErr(stderr, *jsonOutput, fmt.Errorf("failed to read %q: %w", *filePath, err))
		}
		fileSrc = string(raw)
	}
	if fs.NArg() > 0 {
		inlineSrc = strings.Join(fs.Args(), " ")
	} else if *filePath == "" {
		raw, err := io.ReadAll(stdin)
		if err != nil {
			return writeEvalErr(stderr, *jsonOutput, fmt.Errorf("failed to read stdin: %w", err))
		}
		inlineSrc = string(raw)
	}

	if strings.TrimSpace(fileSrc) == "" && strings.TrimSpace(inlineSrc) == "" {
		return writeEvalErr(stderr, *jsonOutput, fmt.Errorf("no S-expression input provided (pass an expression, -f <file>, or pipe via stdin)"))
	}

	var exprs []lang.Value
	if strings.TrimSpace(fileSrc) != "" {
		parsed, err := lang.Parse(fileSrc)
		if err != nil {
			return writeEvalErr(stderr, *jsonOutput, err)
		}
		exprs = append(exprs, parsed...)
	}
	if strings.TrimSpace(inlineSrc) != "" {
		parsed, err := lang.Parse(inlineSrc)
		if err != nil {
			return writeEvalErr(stderr, *jsonOutput, err)
		}
		exprs = append(exprs, parsed...)
	}

	var astRoot lang.Value
	if len(exprs) == 1 {
		astRoot = exprs[0]
	} else {
		astRoot = lang.List{Items: exprs}
	}
	astHash := lang.Hash(astRoot)

	if *hashOnly {
		if *jsonOutput {
			b, _ := json.Marshal(evalJSONOutput{OK: true, Hash: astHash})
			fmt.Fprintln(stdout, string(b))
		} else {
			fmt.Fprintln(stdout, astHash)
		}
		return 0
	}

	env := lang.DefaultEnv().Seal().Fork()
	budget := lang.EvalBudget{
		MaxSteps: *maxSteps,
		MaxDepth: *maxDepth,
	}
	val, err := lang.EvalAllContext(context.Background(), exprs, env, budget)
	if err != nil {
		return writeEvalErr(stderr, *jsonOutput, err)
	}

	rendered := lang.Format(val)
	if *pretty {
		rendered = lang.PrettyPrint(val)
	}

	if *jsonOutput {
		b, _ := json.Marshal(evalJSONOutput{
			OK:    true,
			Value: rendered,
			Hash:  astHash,
		})
		fmt.Fprintln(stdout, string(b))
		return 0
	}

	fmt.Fprintln(stdout, rendered)
	return 0
}

func writeEvalErr(stderr io.Writer, asJSON bool, err error) int {
	var ee *lang.EvalError
	var frames []string
	if errors.As(err, &ee) && ee != nil && len(ee.Frames) > 0 {
		frames = ee.Frames
	}
	if asJSON {
		b, _ := json.Marshal(evalJSONOutput{
			OK:    false,
			Error: err.Error(),
			Stack: frames,
		})
		fmt.Fprintln(stderr, string(b))
		return 1
	}
	fmt.Fprintf(stderr, "Error: %v\n", err)
	if len(frames) > 0 {
		fmt.Fprintf(stderr, "Stack: %s\n", strings.Join(frames, " <- "))
	}
	return 1
}
