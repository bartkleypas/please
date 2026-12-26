package engine

import "runtime/debug"

// Version is injected during the build process using ldflags.
// Example: -ldflags "-X github.com/bartkleypas/please/internal/engine.Version=v1.0.0"
var Version = "dev"

// GitSHA may be injected at build time via ldflags; if empty, ResolveGitSHA falls back to Go build info.
var GitSHA = ""

// ResolveGitSHA returns the build's git commit SHA, preferring ldflags GitSHA,
// then Go's embedded vcs.revision build setting, or "unknown" when unavailable.
func ResolveGitSHA() string {
	if GitSHA != "" {
		return GitSHA
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" && s.Value != "" {
				if len(s.Value) > 12 {
					return s.Value[:12]
				}
				return s.Value
			}
		}
	}
	return "unknown"
}
