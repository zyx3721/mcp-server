package validate

import (
	"testing"
	"time"

	"hitl-diag/mcp/mcp-server/internal/config"
)

func TestParseTimeRangeDefaultWindow(t *testing.T) {
	now := time.Date(2026, 4, 25, 16, 0, 0, 0, time.FixedZone("CST", 8*3600))
	limits := config.Default().QueryLimits

	start, end, err := ParseTimeRange("", "", now, limits)
	if err != nil {
		t.Fatalf("ParseTimeRange() error = %v", err)
	}
	if !end.Equal(now) {
		t.Fatalf("expected end to equal now")
	}
	if end.Sub(start) != 30*time.Minute {
		t.Fatalf("expected default window to be 30m, got %s", end.Sub(start))
	}
}

func TestParseTimeRangeTooLarge(t *testing.T) {
	limits := config.Default().QueryLimits
	_, _, err := ParseTimeRange("2026-04-25T10:00:00+08:00", "2026-04-25T13:00:00+08:00", time.Now(), limits)
	if err == nil {
		t.Fatalf("expected error for large time range")
	}
}

func TestLevels(t *testing.T) {
	levels, err := Levels([]string{"error", "warn", "warn"})
	if err != nil {
		t.Fatalf("Levels() error = %v", err)
	}
	if len(levels) != 2 || levels[0] != "ERROR" || levels[1] != "WARN" {
		t.Fatalf("unexpected levels = %#v", levels)
	}
}
