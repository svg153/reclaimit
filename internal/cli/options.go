package cli

import (
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type stringList []string

func (s *stringList) String() string {
	return strings.Join(*s, ",")
}

func (s *stringList) Set(value string) error {
	if value == "" {
		return errors.New("empty value is not allowed")
	}
	*s = append(*s, value)
	return nil
}

type Options struct {
	Command           string
	HelpTopic         string
	DiffBefore        string
	DiffAfter         string
	Root              string
	Format            string
	GroupMode         string
	GroupDepth        int
	TopFiles          int
	TopGroups         int
	TopEntries        int
	MinCandidateSize  int64
	MaxDepth          int
	Workers           int
	OlderThan         time.Duration
	InactiveProjects  time.Duration
	RiskProfile       string
	SelectionExport   string
	SelectionImport   string
	PlanExport        string
	PlanImport        string
	TargetFreeBytes   int64
	TargetFreeSet     bool
	OutFile           string
	IgnoreFile        string
	RulesFile         string
	ProjectPolicyFile string
	RulePath          string
	HistoryID         string
	HistoryItemID     string
	Destination       string
	IncludeCategories []string
	ExcludeCategories []string
	ExcludeGroups     []string
	ExcludePaths      []string
	Yes               bool
	DryRun            bool
	Quiet             bool
	Anonymous         bool
	VerifyRemote      bool
	LogLevel          string
	Logger            *slog.Logger
}

func ParseConfig(args []string) (Options, error) {
	cfg := Options{
		Command:          "analyze",
		Root:             ".",
		Format:           "plain",
		GroupMode:        "repo",
		GroupDepth:       1,
		TopFiles:         20,
		TopGroups:        20,
		TopEntries:       15,
		MinCandidateSize: 1 << 20,
		MaxDepth:         0,
		Workers:          8,
		RiskProfile:      "balanced",
		LogLevel:         "warn",
	}

	if len(args) > 0 {
		switch args[0] {
		case "history":
			if len(args) == 2 && (args[1] == "-h" || args[1] == "--help") {
				cfg.Command, cfg.HelpTopic = "help", "history"
				return cfg, nil
			}
			if len(args) < 2 {
				return cfg, errors.New("history requires list, show, or restore")
			}
			switch args[1] {
			case "list":
				cfg.Command = "history-list"
				args = args[2:]
			case "restore":
				if len(args) == 3 && (args[2] == "-h" || args[2] == "--help") {
					cfg.Command, cfg.HelpTopic = "help", "history-restore"
					return cfg, nil
				}
				cfg.Command = "history-restore"
				args = args[2:]
			case "show":
				if len(args) == 3 && (args[2] == "-h" || args[2] == "--help") {
					cfg.Command, cfg.HelpTopic = "help", "history-show"
					return cfg, nil
				}
				cfg.Command = "history-show"
				args = args[2:]
			default:
				return cfg, fmt.Errorf("unsupported history subcommand %q", args[1])
			}
		case "rules":
			if len(args) < 2 {
				return cfg, fmt.Errorf("rules requires list, validate, or explain")
			}
			switch args[1] {
			case "validate":
				cfg.Command = "rules-validate"
				args = args[2:]
			case "list":
				cfg.Command = "rules-list"
				args = args[2:]
			case "explain":
				if len(args) == 3 && (args[2] == "-h" || args[2] == "--help") {
					cfg.Command = "help"
					cfg.HelpTopic = "rules-explain"
					return cfg, nil
				}
				if len(args) < 3 || strings.HasPrefix(args[2], "-") {
					return cfg, fmt.Errorf("rules explain requires a path")
				}
				cfg.Command = "rules-explain"
				cfg.RulePath = args[2]
				args = args[3:]
			default:
				return cfg, fmt.Errorf("unsupported rules subcommand %q", args[1])
			}
		case "providers":
			if len(args) == 3 && (args[2] == "-h" || args[2] == "--help") {
				cfg.Command, cfg.HelpTopic = "help", "providers-docker"
				return cfg, nil
			}
			if len(args) < 2 || args[1] != "docker" {
				return cfg, errors.New("providers requires the docker provider")
			}
			cfg.Command = "providers-docker"
			args = args[2:]
		case "help":
			if len(args) > 2 {
				return cfg, fmt.Errorf("unexpected arguments after help topic: %q", strings.Join(args[2:], " "))
			}
			cfg.Command = "help"
			if len(args) > 1 {
				cfg.HelpTopic = args[1]
				if !validHelpTopic(cfg.HelpTopic) {
					return cfg, fmt.Errorf("unknown help topic %q", cfg.HelpTopic)
				}
			}
			return cfg, nil
		case "-h", "--help":
			if len(args) > 1 {
				return cfg, fmt.Errorf("unexpected arguments after %s: %q", args[0], strings.Join(args[1:], " "))
			}
			cfg.Command = "help"
			return cfg, nil
		case "--version", "version":
			if len(args) > 1 {
				return cfg, fmt.Errorf("unexpected arguments after %s: %q", args[0], strings.Join(args[1:], " "))
			}
			cfg.Command = "version"
			return cfg, nil
		case "diff":
			if len(args) == 2 && (args[1] == "-h" || args[1] == "--help") {
				cfg.Command = "help"
				cfg.HelpTopic = "diff"
				return cfg, nil
			}
			if len(args) != 3 {
				return cfg, errors.New("diff requires exactly two JSON report files")
			}
			cfg.Command = "diff"
			cfg.DiffBefore = args[1]
			cfg.DiffAfter = args[2]
			return cfg, nil
		case "analyze", "clean", "classify", "doctor", "tui":
			cfg.Command = args[0]
			args = args[1:]
		default:
			if !strings.HasPrefix(args[0], "-") {
				return cfg, fmt.Errorf("unknown command %q", args[0])
			}
		}
	}
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			cfg.HelpTopic = cfg.Command
			cfg.Command = "help"
			return cfg, nil
		}
	}

	fs := flag.NewFlagSet("reclaimit", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprint(os.Stderr, UsageText(cfg.Command))
	}

	fs.StringVar(&cfg.Root, "root", cfg.Root, "path to scan")
	if cfg.Command == "history-show" || cfg.Command == "history-restore" {
		fs.StringVar(&cfg.HistoryID, "id", "", "cleanup history operation ID")
	}
	if cfg.Command == "history-restore" {
		fs.StringVar(&cfg.HistoryItemID, "item-id", "", "quarantined history item ID")
		fs.StringVar(&cfg.Destination, "destination", "", "new destination path inside the recorded root")
	}
	fs.StringVar(&cfg.Format, "format", cfg.Format, "output format: plain, markdown or json")
	fs.StringVar(&cfg.GroupMode, "group-mode", cfg.GroupMode, "group candidates by repo or depth")
	fs.IntVar(&cfg.GroupDepth, "group-depth", cfg.GroupDepth, "depth to use when group-mode=depth")
	fs.IntVar(&cfg.TopFiles, "top-files", cfg.TopFiles, "number of largest files to show")
	fs.IntVar(&cfg.TopGroups, "top-groups", cfg.TopGroups, "number of candidate groups to show")
	fs.IntVar(&cfg.TopEntries, "top-entries", cfg.TopEntries, "number of largest direct children under root to show")
	fs.Int64Var(&cfg.MinCandidateSize, "min-candidate-size", cfg.MinCandidateSize, "minimum candidate size in bytes")
	fs.IntVar(&cfg.MaxDepth, "max-depth", cfg.MaxDepth, "maximum traversal depth; 0 means unlimited")
	var olderThan string
	fs.StringVar(&olderThan, "older-than", "", "include only candidates older than a duration such as 30d or 720h")
	var inactiveProjects string
	fs.StringVar(&inactiveProjects, "inactive-projects", "", "report review-only projects inactive longer than a duration such as 90d")
	fs.StringVar(&cfg.RiskProfile, "risk-profile", cfg.RiskProfile, "risk profile: conservative, balanced or expanded")
	fs.IntVar(&cfg.Workers, "workers", cfg.Workers, "maximum concurrent workers across the complete traversal")
	fs.StringVar(&cfg.OutFile, "out", "", "write the report to a file")
	fs.StringVar(&cfg.IgnoreFile, "ignore-file", "", "path to a .reclaimitignore file with exclusion rules")
	fs.StringVar(&cfg.RulesFile, "rules-file", "", "explicit path to a local JSON rule pack")
	fs.StringVar(&cfg.ProjectPolicyFile, "project-policy", "", "explicit path to a local project keep/review policy")
	fs.StringVar(&cfg.SelectionExport, "export-selection", "", "write the reviewed selection to a versioned JSON manifest")
	fs.StringVar(&cfg.SelectionImport, "import-selection", "", "load and validate a versioned JSON selection manifest")
	fs.StringVar(&cfg.PlanExport, "export-plan", "", "write a reviewed cleanup plan for a later dry run or apply")
	targetFreeBytes := int64(-1 << 63)
	fs.Int64Var(&targetFreeBytes, "target-free-bytes", -1<<63, "plan candidates to reach this available free-space target (requires --export-plan)")
	fs.StringVar(&cfg.PlanImport, "plan", "", "load and validate a cleanup plan for clean")
	fs.BoolVar(&cfg.Yes, "yes", false, "confirm destructive cleanup when using clean")
	fs.StringVar(&cfg.LogLevel, "log-level", cfg.LogLevel, "log verbosity sent to stderr: debug, info, warn or error")
	fs.BoolVar(&cfg.DryRun, "dry-run", false, "preview cleanup without deleting files")
	fs.BoolVar(&cfg.Quiet, "quiet", false, "suppress non-essential output (sets log level to error)")
	fs.BoolVar(&cfg.Anonymous, "anonymous", false, "redact root, path, and group values in generated reports")
	fs.BoolVar(&cfg.VerifyRemote, "verify-remote", false, "explicitly query configured remotes during classify (uses network; never updates refs)")

	includeCategories := stringList{}
	excludeCategories := stringList{}
	excludeGroups := stringList{}
	excludePaths := stringList{}
	fs.Var(&includeCategories, "include-category", "limit to a category (repeatable)")
	fs.Var(&excludeCategories, "exclude-category", "exclude a category (repeatable)")
	fs.Var(&excludeGroups, "exclude-group", "exclude a group path prefix (repeatable)")
	fs.Var(&excludePaths, "exclude-path", "exclude a specific candidate path (repeatable)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			cfg.HelpTopic = cfg.Command
			cfg.Command = "help"
			return cfg, nil
		}
		return cfg, err
	}
	if fs.NArg() > 0 {
		return cfg, fmt.Errorf("unexpected positional arguments: %q", strings.Join(fs.Args(), " "))
	}
	if targetFreeBytes < 0 && targetFreeBytes != -1<<63 {
		return cfg, errors.New("--target-free-bytes must be non-negative")
	}
	if targetFreeBytes >= 0 {
		cfg.TargetFreeBytes = targetFreeBytes
		cfg.TargetFreeSet = true
	}

	cfg.IncludeCategories = append(cfg.IncludeCategories, includeCategories...)
	cfg.ExcludeCategories = append(cfg.ExcludeCategories, excludeCategories...)
	cfg.ExcludeGroups = append(cfg.ExcludeGroups, excludeGroups...)
	cfg.ExcludePaths = append(cfg.ExcludePaths, excludePaths...)
	if cfg.SelectionImport != "" && cfg.PlanImport != "" {
		return cfg, errors.New("--plan and --import-selection cannot be used together")
	}
	if cfg.SelectionExport != "" && cfg.PlanExport != "" {
		return cfg, errors.New("--export-plan and --export-selection cannot be used together")
	}
	if cfg.PlanImport != "" && cfg.Command != "clean" {
		return cfg, errors.New("--plan is only supported with clean")
	}
	if cfg.TargetFreeSet && (cfg.Command != "analyze" || cfg.PlanExport == "") {
		return cfg, errors.New("--target-free-bytes requires analyze and --export-plan")
	}
	if cfg.Command == "rules-validate" && cfg.RulesFile == "" {
		return cfg, errors.New("rules validate requires --rules-file")
	}
	if cfg.RulesFile != "" && cfg.Command != "rules-validate" && cfg.Command != "rules-list" && cfg.Command != "rules-explain" && cfg.Command != "analyze" && cfg.Command != "clean" {
		return cfg, errors.New("--rules-file is supported only with analyze, clean, and rules commands")
	}
	if cfg.ProjectPolicyFile != "" && cfg.Command != "analyze" && cfg.Command != "clean" && cfg.Command != "tui" {
		return cfg, errors.New("--project-policy is supported only with analyze, clean, and tui")
	}
	if (cfg.Command == "rules-list" || cfg.Command == "rules-explain") && cfg.Format == "markdown" {
		return cfg, errors.New("rules list and explain support plain or json output")
	}
	if cfg.Command == "providers-docker" && cfg.Format == "markdown" {
		return cfg, errors.New("providers docker supports plain or json output")
	}

	if (cfg.Command == "history-list" || cfg.Command == "history-show") && cfg.Format == "markdown" {
		return cfg, errors.New("history commands support plain or json output")
	}
	if cfg.Command == "history-show" && cfg.HistoryID == "" {
		return cfg, errors.New("history show requires --id")
	}
	if cfg.Command == "history-restore" {
		if cfg.HistoryID == "" || cfg.HistoryItemID == "" || cfg.Destination == "" {
			return cfg, errors.New("history restore requires --id, --item-id, and --destination")
		}
		if cfg.Format != "plain" {
			return cfg, errors.New("history restore supports plain output only")
		}
	}
	if cfg.Format == "sarif" && cfg.Command != "analyze" {
		return cfg, errors.New("SARIF format is only supported for analyze")
	}
	if cfg.Format != "plain" && cfg.Format != "markdown" && cfg.Format != "json" && cfg.Format != "sarif" {
		return cfg, fmt.Errorf("unsupported format %q", cfg.Format)
	}
	if cfg.GroupMode != "repo" && cfg.GroupMode != "depth" {
		return cfg, fmt.Errorf("unsupported group mode %q", cfg.GroupMode)
	}
	if cfg.GroupDepth < 1 {
		return cfg, errors.New("group-depth must be >= 1")
	}
	if cfg.TopFiles < 1 || cfg.TopGroups < 1 || cfg.TopEntries < 1 {
		return cfg, errors.New("top limits must be >= 1")
	}
	if olderThan != "" {
		parsedAge, err := parseAgeDuration(olderThan)
		if err != nil {
			return cfg, err
		}
		cfg.OlderThan = parsedAge
	}
	if inactiveProjects != "" {
		parsedAge, err := parseAgeDuration(inactiveProjects)
		if err != nil {
			return cfg, fmt.Errorf("invalid inactive-projects duration: %w", err)
		}
		cfg.InactiveProjects = parsedAge
	}
	if cfg.MinCandidateSize < 0 {
		return cfg, errors.New("min-candidate-size must be >= 0")
	}
	if cfg.MaxDepth < 0 {
		return cfg, errors.New("max-depth must be >= 0")
	}
	if cfg.Workers < 1 {
		return cfg, errors.New("workers must be >= 1")
	}
	if cfg.RiskProfile != "conservative" && cfg.RiskProfile != "balanced" && cfg.RiskProfile != "expanded" {
		return cfg, fmt.Errorf("unsupported risk profile %q", cfg.RiskProfile)
	}
	// Load ignore file if provided
	if cfg.IgnoreFile != "" {
		patterns, err := loadIgnoreFile(cfg.IgnoreFile)
		if err != nil {
			return cfg, fmt.Errorf("loading ignore file: %w", err)
		}
		ignoreRoot, err := filepath.Abs(cfg.Root)
		if err != nil {
			return cfg, err
		}
		for _, p := range patterns {
			if !filepath.IsAbs(p) {
				p = filepath.Join(ignoreRoot, p)
			}
			absPath, err := filepath.Abs(p)
			if err != nil {
				return cfg, err
			}
			cfg.ExcludePaths = append(cfg.ExcludePaths, filepath.Clean(absPath))
		}
	}
	if !ValidLogLevel(cfg.LogLevel) {
		return cfg, fmt.Errorf("unsupported log level %q", cfg.LogLevel)
	}

	absRoot, err := filepath.Abs(cfg.Root)
	if err != nil {
		return cfg, err
	}
	cfg.Root = filepath.Clean(absRoot)

	for i, group := range cfg.ExcludeGroups {
		absGroup, err := filepath.Abs(group)
		if err != nil {
			return cfg, err
		}
		cfg.ExcludeGroups[i] = filepath.Clean(absGroup)
	}
	for i, path := range cfg.ExcludePaths {
		absPath, err := filepath.Abs(path)
		if err != nil {
			return cfg, err
		}
		cfg.ExcludePaths[i] = filepath.Clean(absPath)
	}

	return cfg, nil
}

func validHelpTopic(topic string) bool {
	switch topic {
	case "analyze", "clean", "classify", "doctor", "tui", "diff", "rules", "rules-list", "rules-explain", "history", "history-list", "history-show", "history-restore":
		return true
	default:
		return false
	}
}

func loadIgnoreFile(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read ignore file: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	patterns := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, line)
	}
	return patterns, nil
}

func parseAgeDuration(value string) (time.Duration, error) {
	value = strings.TrimSpace(strings.ToLower(value))
	if value == "" {
		return 0, errors.New("older-than must not be empty")
	}
	if strings.HasSuffix(value, "d") {
		days, err := strconv.ParseInt(strings.TrimSuffix(value, "d"), 10, 64)
		if err != nil || days <= 0 {
			return 0, fmt.Errorf("older-than must be a positive duration such as 30d or 720h")
		}
		if days > int64((time.Duration(1<<63-1))/(24*time.Hour)) {
			return 0, errors.New("older-than is too large")
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf("older-than must be a positive duration such as 30d or 720h")
	}
	return duration, nil
}
