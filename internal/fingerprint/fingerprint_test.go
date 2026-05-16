package fingerprint

import (
	"testing"
	"time"

	"hitl-diag/mcp/mcp-server/internal/model"
)

func TestExtractException(t *testing.T) {
	pattern := Extract("org.redisson.client.RedisTimeoutException: command timed out after 5000ms")
	if pattern != "RedisTimeoutException" {
		t.Fatalf("unexpected pattern = %s", pattern)
	}
}

func TestGroup(t *testing.T) {
	now := time.Date(2026, 4, 25, 10, 0, 0, 0, time.UTC)
	stats := Group([]model.LogEntry{
		{
			Timestamp:  now,
			Logger:     "com.demo.RedisClient",
			ThreadName: "http-nio-8080-exec-12",
			Message:    "RedisCommandTimeoutException: command timed out after 5000ms",
		},
		{
			Timestamp:  now.Add(time.Second),
			Logger:     "com.demo.RedisClient",
			ThreadName: "http-nio-8080-exec-13",
			Message:    "RedisCommandTimeoutException: command timed out after 6000ms",
		},
	}, 10)

	if len(stats) != 1 {
		t.Fatalf("expected 1 pattern, got %d", len(stats))
	}
	if stats[0].Count != 2 {
		t.Fatalf("expected count 2, got %d", stats[0].Count)
	}
	if len(stats[0].RelatedThreads) != 1 || stats[0].RelatedThreads[0] != "http-nio-8080-exec-*" {
		t.Fatalf("unexpected related threads = %#v", stats[0].RelatedThreads)
	}
}
