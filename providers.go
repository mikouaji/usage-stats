package main

import (
	"os"

	"usage-stats/internal/usage"
)

// newProviders returns the real providers and the cache path, or sample
// data and no cache when USAGE_STATS_FAKE is set (1, or ratelimited).
func newProviders() ([]usage.Provider, string) {
	if fake := os.Getenv("USAGE_STATS_FAKE"); fake != "" && fake != "0" {
		return []usage.Provider{usage.Fake{Provider: "claude", RateLimited: fake == "ratelimited"}, usage.Fake{Provider: "opencode"}}, ""
	}
	return []usage.Provider{&usage.Claude{}, &usage.OpenCode{}}, usage.DefaultCachePath()
}
