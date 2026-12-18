package observability_test

import (
	"testing"

	"github.com/svrforum/FileHatch/api/handlers"
	"github.com/svrforum/FileHatch/api/observability"
)

// Compile-time guard: main.go converts handlers.FileVersionMetrics directly.
func TestFileVersionStatsConvertsFromHandlers(t *testing.T) {
	c := observability.FileVersionCollector(func() observability.FileVersionStats {
		return observability.FileVersionStats(handlers.FileVersionMetricsSnapshot())
	})
	if c.Name != "file_versions" || c.Collect == nil {
		t.Fatal("unexpected collector")
	}
}
