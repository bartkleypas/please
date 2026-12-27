package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/bartkleypas/please/internal/config"
	"github.com/bartkleypas/please/internal/domain"
	"github.com/bartkleypas/please/internal/engine"
	"github.com/bartkleypas/please/internal/providers"
	"github.com/bartkleypas/please/internal/providers/wire"
	"github.com/bartkleypas/please/internal/server"
	"github.com/bartkleypas/please/internal/storage"
	"github.com/bartkleypas/please/internal/tui"

	tea "github.com/charmbracelet/bubbletea"
)

type arrayFlags []string

func (i *arrayFlags) String() string {
	return strings.Join(*i, ",")
}

func (i *arrayFlags) Set(value string) error {
	*i = append(*i, value)
	return nil
}

func main() {
	// Multicall binary support: if invoked as please-acp (e.g. symlink for Xcode), run ACP server directly
	if filepath.Base(os.Args[0]) == "please-acp" {
		runACP(os.Args[1:])
		return
	}

	// Subcommand routing
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
			runServe(os.Args[2:])
			return
		case "connect":
			runConnect(os.Args[2:])
			return
		case "cert":
			if len(os.Args) > 2 && os.Args[2] == "generate" {
				runCertGenerate(os.Args[3:])
				return
			}
			fmt.Fprintf(os.Stderr, "Usage: please cert generate [options]\n")
			os.Exit(1)
		case "inspect":
			runInspect(os.Args[2:])
			return
		case "context":
			runContext(os.Args[2:])
			return
		case "acp":
			runACP(os.Args[2:])
			return
		case "memory":
			runMemory(os.Args[2:])
			return
		case "init":
			runInit(os.Args[2:])
			return
		case "vault":
			runVault(os.Args[2:])
			return
		case "help", "capabilities":
			runCapabilities(os.Args[2:])
			return
		case "eval":
			runEval(os.Args[2:])
			return
		}
	}

	// Default CLI / TUI flag parsing
	_ = flag.Bool("chat", false, "Start the TUI chat interface (default)")

	vaultPath := flag.String("vault", "", "Path to a custom vault.jsonl or .db file")
	flag.StringVar(vaultPath, "v", "", "Path to a custom vault file (shorthand)")

	configPath := flag.String("config", "", "Path to a custom configuration JSON file")
	flag.StringVar(configPath, "c", "", "Path to a custom configuration JSON file (shorthand)")

	workspacePath := flag.String("workspace", "", "Path to the project workspace directory")
	flag.StringVar(workspacePath, "w", "", "Path to the project workspace directory (shorthand)")

	parent := flag.String("parent", "", "Parent node ID for new message")
	flag.StringVar(parent, "p", "", "Parent node ID (shorthand)")

	jumpID := flag.String("jump", "", "Node ID to jump to in interactive mode")
	flag.StringVar(jumpID, "j", "", "Node ID to jump to in interactive mode (shorthand)")

	serverPort := flag.Int("server", 0, "Start API & visualization server on specified port")
	flag.IntVar(serverPort, "s", 0, "Start server on port (shorthand)")

	noGen := flag.Bool("no-gen", false, "Disable automatic LLM generation when passing a message")
	roleStr := flag.String("role", "", "Override role for the new node (user, assistant, system, tool)")
	versionFlag := flag.Bool("version", false, "Print the application version and exit")

	tempFlag := flag.Float64("temperature", -1.0, "Sampling temperature (e.g., 0.7)")
	flag.Float64Var(tempFlag, "t", -1.0, "Sampling temperature (shorthand)")
	topPFlag := flag.Float64("top-p", -1.0, "Top-p sampling parameter (e.g., 0.9)")
	topKFlag := flag.Int("top-k", -1, "Top-k sampling parameter (e.g., 40)")
	ctxFlag := flag.Int("num-ctx", 0, "Context window size in tokens (e.g., 16384)")
	flag.IntVar(ctxFlag, "ctx", 0, "Context window size in tokens (shorthand)")
	maxTokensFlag := flag.Int("max-tokens", 0, "Maximum response tokens to generate (e.g., 2048)")
	sessionFlag := flag.String("session", "", "Named session identifier (default: from config or 'main')")
	worktreeFlag := flag.Bool("worktree", false, "Enable isolated Git worktree sandboxing for named sessions")
	providerFlag := flag.String("provider", "", "LLM provider backend ('ollama', 'ollama-raw', 'openai')")
	reasoningFlag := flag.String("reasoning", "", "Reasoning effort level ('off', 'low', 'medium', 'high')")
	flag.StringVar(reasoningFlag, "r", "", "Reasoning effort level (shorthand)")

	var images arrayFlags
	flag.Var(&images, "image", "Path to an image to attach (can be specified multiple times)")
	flag.Var(&images, "i", "Path to an image to attach (shorthand)")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "🦉 Please: A DAG-based conversation harness, streaming daemon, and client.\n\n")
		fmt.Fprintf(os.Stderr, "Usage:\n")
		fmt.Fprintf(os.Stderr, "  please                    Start standalone interactive TUI (default)\n")
		fmt.Fprintf(os.Stderr, "  please help [options]     Show compiled capability map & CLI commands (--json, --policy)\n")
		fmt.Fprintf(os.Stderr, "  please capabilities       Alias for 'please help'\n")
		fmt.Fprintf(os.Stderr, "  please eval [expr|-f]     Evaluate or hash S-expressions using internal/lang\n")
		fmt.Fprintf(os.Stderr, "  please serve [options]    Start the API & streaming engine daemon\n")
		fmt.Fprintf(os.Stderr, "  please connect [url]      Connect TUI to a remote Please daemon\n")
		fmt.Fprintf(os.Stderr, "  please acp [options]      Start Agent Client Protocol (ACP) stdio JSON-RPC server\n")
		fmt.Fprintf(os.Stderr, "  please cert generate      Generate 20-year internal Root CA and Server certificates\n")
		fmt.Fprintf(os.Stderr, "  please memory [command]   Inspect, list, diagnose, and prune persistent agent memories\n")
		fmt.Fprintf(os.Stderr, "  please inspect <node-id>  Inspect node lineage, token costs & resonance scores\n")
		fmt.Fprintf(os.Stderr, "  please context <node-id>  Inspect reconstructed prompt messages sent to LLM\n\n")
		fmt.Fprintf(os.Stderr, "Options:\n")
		fmt.Fprintf(os.Stderr, "  -v, --vault <path>     Path to a custom vault file\n")
		fmt.Fprintf(os.Stderr, "  -c, --config <path>    Path to a custom configuration JSON file\n")
		fmt.Fprintf(os.Stderr, "  -w, --workspace <path> Path to project workspace directory\n")
		fmt.Fprintf(os.Stderr, "      --worktree         Enable isolated Git worktree sandboxing\n")
		fmt.Fprintf(os.Stderr, "  -p, --parent <id>      Parent node ID for new message\n")
		fmt.Fprintf(os.Stderr, "  -j, --jump <id>        Node ID to jump to in interactive mode\n")
		fmt.Fprintf(os.Stderr, "      --session <name>   Named session identifier (default: 'main')\n")
		fmt.Fprintf(os.Stderr, "  -s, --server <port>    Start API & visualization server on port alongside TUI\n")
		fmt.Fprintf(os.Stderr, "  -t, --temperature <f>  Sampling temperature (0.0 - 2.0)\n")
		fmt.Fprintf(os.Stderr, "      --top-p <f>        Top-p nucleus sampling (0.0 - 1.0)\n")
		fmt.Fprintf(os.Stderr, "      --top-k <i>        Top-k sampling\n")
		fmt.Fprintf(os.Stderr, "      --ctx, --num-ctx   Context window size in tokens\n")
		fmt.Fprintf(os.Stderr, "      --max-tokens <i>   Maximum generation tokens\n")
		fmt.Fprintf(os.Stderr, "      --no-gen           Disable auto-generation when passing a message\n")
		fmt.Fprintf(os.Stderr, "      --provider <name>  LLM provider backend ('ollama', 'ollama-raw', 'openai')\n")
		fmt.Fprintf(os.Stderr, "  -r, --reasoning <lvl>  Reasoning effort level ('off', 'low', 'medium', 'high')\n")
		fmt.Fprintf(os.Stderr, "      --role <role>      Override role (user, tool, system, assistant)\n")
		fmt.Fprintf(os.Stderr, "\nCommands inside the TUI:\n")
		fmt.Fprintf(os.Stderr, "  /help    Show internal command list\n")
		fmt.Fprintf(os.Stderr, "  /map     Visualize conversation branches\n")
		fmt.Fprintf(os.Stderr, "  /config  View or adjust model and runner settings\n")
		fmt.Fprintf(os.Stderr, "  /server  Control the web visualization server\n")
	}

	flag.Parse()

	if *versionFlag {
		fmt.Printf("please version %s\n", engine.Version)
		os.Exit(0)
	}

	// Load Configuration
	var cfg *config.Config
	var err error
	if *configPath != "" {
		cfg, err = config.LoadConfigFile(*configPath)
	} else {
		cfg, err = config.LoadConfig()
	}
	if err != nil {
		fmt.Printf("Configuration error: %v\n", err)
		os.Exit(1)
	}

	if *workspacePath != "" {
		cfg.Server.WorkspaceDir = *workspacePath
	}
	if *worktreeFlag {
		if cfg.Server == nil {
			cfg.Server = &config.ServerConfig{}
		}
		cfg.Server.WorktreeIsolation = worktreeFlag
	}

	// Apply CLI flag overrides to cfg.Server.Options
	if *tempFlag >= 0 || *topPFlag >= 0 || *topKFlag >= 0 || *ctxFlag > 0 || *maxTokensFlag > 0 || *reasoningFlag != "" {
		if cfg.Server.Options == nil {
			cfg.Server.Options = &domain.ModelOptions{}
		}
		if *tempFlag >= 0 {
			cfg.Server.Options.Temperature = tempFlag
		}
		if *topPFlag >= 0 {
			cfg.Server.Options.TopP = topPFlag
		}
		if *topKFlag >= 0 {
			cfg.Server.Options.TopK = topKFlag
		}
		if *ctxFlag > 0 {
			cfg.Server.Options.NumCtx = ctxFlag
		}
		if *maxTokensFlag > 0 {
			cfg.Server.Options.MaxTokens = maxTokensFlag
		}
		if *reasoningFlag != "" {
			cfg.Server.Options.ReasoningEffort = *reasoningFlag
		}
	}

	// Initialize Storage
	finalVaultPath := cfg.Server.VaultPath
	if *vaultPath != "" {
		finalVaultPath = *vaultPath
	}

	storageType := cfg.Server.StorageType
	if strings.HasSuffix(finalVaultPath, ".db") {
		storageType = "sqlite"
	} else if strings.HasSuffix(finalVaultPath, ".jsonl") {
		storageType = "jsonl"
	}

	var strg storage.Storage
	if storageType == "sqlite" {
		strg, err = storage.NewSQLiteStorage(finalVaultPath, cfg.Server.EncryptionKey)
		if err != nil {
			fmt.Printf("Error initializing sqlite storage: %v\n", err)
			os.Exit(1)
		}
	} else {
		strg = storage.NewJSONLStorage(finalVaultPath, cfg.Server.EncryptionKey)
	}

	graph, lastID, err := strg.LoadGraph()
	if err != nil {
		fmt.Printf("Error loading graph: %v\n", err)
		os.Exit(1)
	}

	if *providerFlag != "" {
		cfg.Server.Provider = *providerFlag
	}

	provider := createProvider(cfg)
	mgr := engine.NewManager(graph, strg)
	mgr.ApplyConfig(cfg)
	mgr.RegisterDefaultTools(cfg.GetWorkspaceDir())
	webServer := server.NewServerWithProvider(mgr, provider, cfg)

	// Determine if we have a message from args or stdin
	var pipedContent string
	var pipedRole domain.Role = domain.RoleTool

	stat, statErr := os.Stdin.Stat()
	if statErr == nil && (stat.Mode()&os.ModeCharDevice) == 0 {
		bytes, err := io.ReadAll(os.Stdin)
		if err == nil {
			pipedContent = strings.TrimSpace(string(bytes))
		}
	}

	var argContent string
	if flag.NArg() > 0 {
		argContent = strings.Join(flag.Args(), " ")
	}

	if *roleStr != "" {
		pipedRole = domain.Role(*roleStr)
	}

	sessionName := cfg.GetSession()
	if *sessionFlag != "" {
		sessionName = *sessionFlag
	}

	// Handle Message Mode
	if pipedContent != "" || argContent != "" {
		if depth, parentSess, recursed := engine.IsSubprocessRecursion(); recursed {
			if parentSess != "" && sessionName == parentSess {
				fmt.Fprintf(os.Stderr, "security error: subprocess at PLEASE_HARNESS_DEPTH=%d is prohibited from mutating active parent session %q\n", depth, parentSess)
				os.Exit(1)
			}
		}

		parentID := *parent
		if parentID == "" {
			if pipedContent != "" && pipedRole == domain.RoleSystem {
				parentID = ""
			} else {
				if headID, err := strg.GetSessionHead(sessionName); err == nil && headID != "" {
					parentID = headID
				} else {
					parentID = lastID
				}
			}
		}

		var finalID string

		if pipedContent != "" {
			newNode, err := mgr.CreateNode(parentID, pipedRole, pipedContent, false)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error creating piped node: %v\n", err)
				os.Exit(1)
			}
			finalID = newNode.ID
			parentID = finalID
		}

		if argContent != "" {
			newNode, err := mgr.CreateNode(parentID, domain.RoleUser, argContent, false)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error creating message node: %v\n", err)
				os.Exit(1)
			}
			finalID = newNode.ID
		}

		if len(images) > 0 {
			finalNode, err := mgr.GetNode(finalID)
			if err == nil {
				mgr.AttachImages(finalNode, images)
				_ = mgr.Storage.SaveNode(finalNode)
			}
		}

		if !*noGen {
			harness := engine.NewSessionHarness(mgr, provider, cfg)
			if _, _, recursed := engine.IsSubprocessRecursion(); recursed {
				harness.PermissionGate = func(ctx context.Context, sessionID string, call domain.ToolCall) (bool, error) {
					return false, nil
				}
			}
			assistantNode, err := harness.ExecuteTurn(context.Background(), engine.TurnRequest{
				SessionID:  sessionName,
				UserNodeID: finalID,
			}, nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error generating response: %v\n", err)
				os.Exit(1)
			}
			if assistantNode != nil {
				finalID = assistantNode.ID
			}
		}

		_ = strg.SaveSessionHead(sessionName, finalID)
		fmt.Println(finalID)
		os.Exit(0)
	}

	// Handle legacy server flag
	if *serverPort > 0 {
		if err := webServer.Start(*serverPort); err != nil {
			fmt.Printf("Error starting web server: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Web server started on http://localhost:%d\n", *serverPort)
	}

	// Start Standalone TUI
	startID := lastID
	if headID, err := strg.GetSessionHead(sessionName); err == nil && headID != "" {
		if _, err := graph.GetNode(headID); err == nil {
			startID = headID
		}
	}
	if *jumpID != "" {
		startID = *jumpID
	}

	harness := engine.NewSessionHarness(mgr, provider, cfg)
	localProvider := engine.NewLocalHarnessProvider(harness, sessionName)
	m := tui.NewModel(cfg, graph, strg, localProvider, startID)
	m.SessionID = sessionName
	m.Server = webServer
	p := tea.NewProgram(&m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Printf("Alas, there was an error running the TUI: %v\n", err)
		os.Exit(1)
	}
}

func runServe(args []string) {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.Int("port", 8080, "Port to listen on")
	fs.IntVar(port, "p", 8080, "Port to listen on (shorthand)")
	host := fs.String("host", "127.0.0.1", "Host address to bind to")
	fs.StringVar(host, "H", "127.0.0.1", "Host address to bind to (shorthand)")

	tlsFlag := fs.Bool("tls", false, "Enable TLS (HTTPS)")
	certFile := fs.String("cert", "", "Path to TLS certificate file")
	keyFile := fs.String("key", "", "Path to TLS private key file")
	genCerts := fs.Bool("generate-certs", false, "Automatically generate 20-year internal certificates if missing")
	tokenFlag := fs.String("token", "", "Pre-shared bearer token for authentication")
	vaultPath := fs.String("vault", "", "Path to vault file")
	workspacePath := fs.String("workspace", "", "Path to workspace directory")
	worktreeFlag := fs.Bool("worktree", false, "Enable isolated Git worktree sandboxing for concurrent sessions")
	providerFlag := fs.String("provider", "", "LLM provider backend ('ollama', 'ollama-raw', 'openai')")
	reasoningFlag := fs.String("reasoning", "", "Reasoning effort level ('off', 'low', 'medium', 'high')")
	fs.StringVar(reasoningFlag, "r", "", "Reasoning effort level (shorthand)")
	configPath := fs.String("config", "", "Path to configuration file")
	fs.StringVar(configPath, "c", "", "Path to configuration file (shorthand)")

	_ = fs.Parse(args)

	var cfg *config.Config
	var err error
	if *configPath != "" {
		cfg, err = config.LoadConfigFile(*configPath)
	} else {
		cfg, err = config.LoadConfig()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Configuration error: %v\n", err)
		os.Exit(1)
	}

	if *workspacePath != "" {
		cfg.Server.WorkspaceDir = *workspacePath
	}
	if *worktreeFlag {
		cfg.Server.WorktreeIsolation = worktreeFlag
	}
	if *tokenFlag != "" {
		cfg.Server.AuthToken = *tokenFlag
	}
	if *providerFlag != "" {
		cfg.Server.Provider = *providerFlag
	}
	if *reasoningFlag != "" {
		if cfg.Server.Options == nil {
			cfg.Server.Options = &domain.ModelOptions{}
		}
		cfg.Server.Options.ReasoningEffort = *reasoningFlag
	}

	finalVaultPath := cfg.Server.VaultPath
	if *vaultPath != "" {
		finalVaultPath = *vaultPath
	}

	storageType := cfg.Server.StorageType
	if strings.HasSuffix(finalVaultPath, ".db") {
		storageType = "sqlite"
	} else if strings.HasSuffix(finalVaultPath, ".jsonl") {
		storageType = "jsonl"
	}

	var strg storage.Storage
	if storageType == "sqlite" {
		strg, err = storage.NewSQLiteStorage(finalVaultPath, cfg.Server.EncryptionKey)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error initializing sqlite storage: %v\n", err)
			os.Exit(1)
		}
	} else {
		strg = storage.NewJSONLStorage(finalVaultPath, cfg.Server.EncryptionKey)
	}

	graph, _, err := strg.LoadGraph()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading graph: %v\n", err)
		os.Exit(1)
	}

	provider := createProvider(cfg)

	mgr := engine.NewManager(graph, strg)
	mgr.ApplyConfig(cfg)
	mgr.RegisterDefaultTools(cfg.GetWorkspaceDir())

	srv := server.NewServerWithProvider(mgr, provider, cfg)
	if cfg.Server.AuthToken != "" {
		srv.SetAuthToken(cfg.Server.AuthToken)
	}

	protocol := "http"
	if *tlsFlag {
		protocol = "https"
		cFile := *certFile
		kFile := *keyFile

		if cFile == "" && cfg.Server.TLSCertFile != "" {
			cFile = cfg.Server.TLSCertFile
			kFile = cfg.Server.TLSKeyFile
		}

		if cFile == "" || kFile == "" || *genCerts {
			cfgDir, _ := config.GetConfigDir()
			certDir := filepath.Join(cfgDir, "certs")
			if _, statErr := os.Stat(filepath.Join(certDir, "server.crt")); os.IsNotExist(statErr) || *genCerts {
				bundle, genErr := server.Generate20YearCerts(certDir, []string{*host, "localhost", "127.0.0.1", "please.local"})
				if genErr != nil {
					fmt.Fprintf(os.Stderr, "Failed to generate certificates: %v\n", genErr)
					os.Exit(1)
				}
				cFile = bundle.ServerCertPath
				kFile = bundle.ServerKeyPath
				fmt.Printf("🔐 Generated 20-year internal certificates in %s\n", certDir)
			} else {
				cFile = filepath.Join(certDir, "server.crt")
				kFile = filepath.Join(certDir, "server.key")
			}
		}

		if err := srv.StartTLS(*port, *host, cFile, kFile); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to start TLS server: %v\n", err)
			os.Exit(1)
		}
	} else {
		if err := srv.StartWithHost(*port, *host); err != nil {
			fmt.Fprintf(os.Stderr, "Failed to start server: %v\n", err)
			os.Exit(1)
		}
	}

	authStatus := "disabled (open local)"
	if cfg.Server.AuthToken != "" {
		authStatus = "enabled (Bearer token active)"
	}

	fmt.Printf("\n🦉 Please Engine Daemon v%s\n", engine.Version)
	fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	fmt.Printf("  • Endpoint:       %s://%s:%d\n", protocol, *host, *port)
	fmt.Printf("  • Vault:          %s (%s)\n", finalVaultPath, storageType)
	fmt.Printf("  • Provider:       %s (%s)\n", cfg.Server.Provider, cfg.Server.Model)
	fmt.Printf("  • Authentication: %s\n", authStatus)
	fmt.Printf("  • SSE Stream:     %s://%s:%d/api/v1/chat/stream\n", protocol, *host, *port)
	fmt.Printf("  • Graph REST:     %s://%s:%d/api/v1/graph\n", protocol, *host, *port)
	fmt.Printf("  • Web View:       %s://%s:%d/\n", protocol, *host, *port)
	fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	fmt.Printf("Ready for client connections. Press Ctrl+C to stop.\n\n")

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	<-sigChan

	fmt.Println("\nShutting down engine daemon gracefully...")
	_ = srv.Stop()
	fmt.Println("Server stopped.")
}

func runConnect(args []string) {
	fs := flag.NewFlagSet("connect", flag.ExitOnError)
	tokenFlag := fs.String("token", "", "Bearer token for daemon authentication")
	caCertFlag := fs.String("ca-cert", "", "Path to root CA certificate for TLS verification")
	jumpID := fs.String("jump", "", "Node ID to jump to in interactive mode")
	fs.StringVar(jumpID, "j", "", "Node ID to jump to in interactive mode (shorthand)")
	sessionFlag := fs.String("session", "", "Named session identifier (default: from config or 'main')")
	configPath := fs.String("config", "", "Path to configuration file")
	fs.StringVar(configPath, "c", "", "Path to configuration file (shorthand)")

	var flagArgs []string
	var posArgs []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.HasPrefix(arg, "-") {
			flagArgs = append(flagArgs, arg)
			if !strings.Contains(arg, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				flagArgs = append(flagArgs, args[i])
			}
		} else {
			posArgs = append(posArgs, arg)
		}
	}

	_ = fs.Parse(flagArgs)

	var cfg *config.Config
	var err error
	if *configPath != "" {
		cfg, err = config.LoadConfigFile(*configPath)
	} else {
		cfg, err = config.LoadConfig()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Configuration error: %v\n", err)
		os.Exit(1)
	}

	sessionName := cfg.GetSession()
	if *sessionFlag != "" {
		sessionName = *sessionFlag
	}

	remoteURL := "http://127.0.0.1:8080"
	if cfg.Client != nil && cfg.Client.RemoteURL != "" {
		remoteURL = cfg.Client.RemoteURL
	}
	if len(posArgs) > 0 {
		remoteURL = posArgs[0]
	}

	token := ""
	if cfg.Client != nil && cfg.Client.AuthToken != "" {
		token = cfg.Client.AuthToken
	}
	if *tokenFlag != "" {
		token = *tokenFlag
	}

	caCert := ""
	if cfg.Client != nil && cfg.Client.CACertPath != "" {
		caCert = cfg.Client.CACertPath
	}
	if *caCertFlag != "" {
		caCert = *caCertFlag
	}

	// 1. Create RemoteDaemonProvider
	provider, err := providers.NewRemoteDaemonProvider(remoteURL, token, caCert)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize remote provider: %v\n", err)
		os.Exit(1)
	}
	provider.SessionID = sessionName

	// 2. Initialize RemoteDaemonStorage
	strg, err := storage.NewRemoteDaemonStorage(remoteURL, token, caCert)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize remote storage: %v\n", err)
		os.Exit(1)
	}
	strg.SessionID = sessionName

	// 3. Pull initial graph from daemon
	graph, lastID, err := strg.LoadGraph()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to connect to daemon at %s: %v\n", remoteURL, err)
		fmt.Fprintf(os.Stderr, "Ensure the daemon is running with: please serve\n")
		os.Exit(1)
	}

	startID := lastID
	if headID, err := strg.GetSessionHead(sessionName); err == nil && headID != "" {
		if _, err := graph.GetNode(headID); err == nil {
			startID = headID
		}
	}
	if *jumpID != "" {
		startID = *jumpID
	}

	m := tui.NewModel(cfg, graph, strg, provider, startID)
	m.SessionID = sessionName
	m.RemoteURL = remoteURL
	p := tea.NewProgram(&m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error running TUI: %v\n", err)
		os.Exit(1)
	}
}

func runCertGenerate(args []string) {
	fs := flag.NewFlagSet("cert generate", flag.ExitOnError)
	dir := fs.String("dir", "", "Output directory for certificates")
	hosts := fs.String("hosts", "localhost,127.0.0.1,please.local", "Comma-separated hostnames/IPs for SANs")
	_ = fs.Parse(args)

	outDir := *dir
	if outDir == "" {
		cfgDir, err := config.GetConfigDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Could not determine config directory: %v\n", err)
			os.Exit(1)
		}
		outDir = filepath.Join(cfgDir, "certs")
	}

	hostList := strings.Split(*hosts, ",")
	bundle, err := server.Generate20YearCerts(outDir, hostList)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error generating certificates: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("\n✨ 20-Year Internal Certificates Generated Successfully!\n")
	fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	fmt.Printf("  • Root CA Cert:    %s\n", bundle.CACertPath)
	fmt.Printf("  • Root CA Key:     %s (Keep private!)\n", bundle.CAKeyPath)
	fmt.Printf("  • Server Cert:     %s\n", bundle.ServerCertPath)
	fmt.Printf("  • Server Key:      %s\n", bundle.ServerKeyPath)
	fmt.Printf("  • Validity:        20 Years (7,300 Days)\n")
	fmt.Printf("  • SANs:            %s\n", strings.Join(hostList, ", "))
	fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	fmt.Printf("To use with daemon:\n")
	fmt.Printf("  please serve --tls --cert %s --key %s\n\n", bundle.ServerCertPath, bundle.ServerKeyPath)
}

func createProvider(cfg *config.Config) providers.Provider {
	switch strings.ToLower(strings.TrimSpace(cfg.Server.Provider)) {
	case "openai":
		return providers.NewOpenAIProvider(cfg.Server.Endpoint, cfg.Server.Model, cfg.Server.APIKey, cfg.Server.Options)
	case "ollama-raw", "raw", "raw-wire", "ollama_raw":
		effort := "medium"
		if cfg.Server.Options != nil && cfg.Server.Options.ReasoningEffort != "" {
			effort = cfg.Server.Options.ReasoningEffort
		}
		codec := wire.NewGemma4Codec(wire.WithReasoningEffort(effort))
		return providers.NewRawWireProvider(cfg.Server.Endpoint, cfg.Server.Model, codec, cfg.Server.Options)
	default:
		return providers.NewOllamaProvider(cfg.Server.Endpoint, cfg.Server.Model, cfg.Server.Options)
	}
}
