package fingerprint

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"hitl-diag/mcp/mcp-server/internal/model"
)

var exceptionPattern = regexp.MustCompile(`([A-Za-z0-9_.$]+(?:Exception|Error|Timeout|RejectedExecution|OutOfMemoryError|OOM))`)
var traceIDPattern = regexp.MustCompile(`(?i)\b(trace[_-]?id|request[_-]?id|span[_-]?id)[=:]\s*[a-z0-9\-]+\b`)
var uuidPattern = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\b`)
var ipPattern = regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}(?::\d+)?\b`)
var numberPattern = regexp.MustCompile(`\b\d+\b`)
var spacePattern = regexp.MustCompile(`\s+`)
var trailingThreadDigits = regexp.MustCompile(`-\d+$`)

type Stats struct {
	Pattern        string
	Count          int
	FirstSeen      time.Time
	LastSeen       time.Time
	SampleMessage  string
	RelatedLoggers []string
	RelatedThreads []string
}

func Extract(message string) string {
	oneLine := strings.TrimSpace(strings.Split(message, "\n")[0])
	if oneLine == "" {
		return "UNKNOWN"
	}

	if match := exceptionPattern.FindStringSubmatch(oneLine); len(match) > 1 {
		name := match[1]
		if idx := strings.LastIndex(name, "."); idx >= 0 && idx < len(name)-1 {
			name = name[idx+1:]
		}
		return name
	}

	normalized := traceIDPattern.ReplaceAllString(oneLine, "$1=<ID>")
	normalized = uuidPattern.ReplaceAllString(normalized, "<UUID>")
	normalized = ipPattern.ReplaceAllString(normalized, "<IP>")
	normalized = numberPattern.ReplaceAllString(normalized, "<NUM>")
	normalized = spacePattern.ReplaceAllString(normalized, " ")
	normalized = strings.TrimSpace(normalized)
	if len(normalized) > 120 {
		normalized = normalized[:120]
	}
	if normalized == "" {
		return "UNKNOWN"
	}
	return normalized
}

func NormalizeThread(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return trailingThreadDigits.ReplaceAllString(name, "-*")
}

func Group(entries []model.LogEntry, topN int) []Stats {
	if len(entries) == 0 {
		return nil
	}

	type bucket struct {
		stats   Stats
		loggers map[string]struct{}
		threads map[string]struct{}
	}

	groups := make(map[string]*bucket)
	for _, entry := range entries {
		pattern := Extract(entry.Message)
		item, ok := groups[pattern]
		if !ok {
			item = &bucket{
				stats: Stats{
					Pattern:       pattern,
					FirstSeen:     entry.Timestamp,
					LastSeen:      entry.Timestamp,
					SampleMessage: strings.TrimSpace(entry.Message),
				},
				loggers: make(map[string]struct{}),
				threads: make(map[string]struct{}),
			}
			groups[pattern] = item
		}

		item.stats.Count++
		if entry.Timestamp.Before(item.stats.FirstSeen) || item.stats.FirstSeen.IsZero() {
			item.stats.FirstSeen = entry.Timestamp
		}
		if entry.Timestamp.After(item.stats.LastSeen) {
			item.stats.LastSeen = entry.Timestamp
		}
		if item.stats.SampleMessage == "" {
			item.stats.SampleMessage = strings.TrimSpace(entry.Message)
		}
		if logger := strings.TrimSpace(entry.Logger); logger != "" {
			item.loggers[logger] = struct{}{}
		}
		if thread := NormalizeThread(entry.ThreadName); thread != "" {
			item.threads[thread] = struct{}{}
		}
	}

	out := make([]Stats, 0, len(groups))
	for _, item := range groups {
		item.stats.RelatedLoggers = keys(item.loggers)
		item.stats.RelatedThreads = keys(item.threads)
		out = append(out, item.stats)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Count == out[j].Count {
			return out[i].Pattern < out[j].Pattern
		}
		return out[i].Count > out[j].Count
	})

	if topN > 0 && len(out) > topN {
		out = out[:topN]
	}
	return out
}

func keys(values map[string]struct{}) []string {
	if len(values) == 0 {
		return nil
	}
	out := make([]string, 0, len(values))
	for key := range values {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}
