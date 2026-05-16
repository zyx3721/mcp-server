package validate

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"hitl-diag/mcp/mcp-server/internal/config"
)

var allowedLevels = []string{"DEBUG", "INFO", "WARN", "ERROR", "FATAL"}
var allowedIntervals = []string{"1m", "5m", "15m", "30m", "1h"}
var allowedTimelineGroups = []string{"log.level", "service.name", "host.name"}
var allowedKeywordGroups = []string{"service.name", "host.name", "log.logger"}

func ParseTimeRange(startText, endText string, now time.Time, limits config.QueryLimits) (time.Time, time.Time, error) {
	var start, end time.Time
	var err error

	if strings.TrimSpace(startText) == "" && strings.TrimSpace(endText) == "" {
		end = now
		start = end.Add(-time.Duration(limits.DefaultTimeRangeMinutes) * time.Minute)
	} else {
		if strings.TrimSpace(startText) == "" || strings.TrimSpace(endText) == "" {
			return time.Time{}, time.Time{}, errors.New("start_time and end_time must both be provided")
		}
		start, err = time.Parse(time.RFC3339, startText)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid start_time: %w", err)
		}
		end, err = time.Parse(time.RFC3339, endText)
		if err != nil {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid end_time: %w", err)
		}
	}

	if end.Before(start) {
		return time.Time{}, time.Time{}, errors.New("end_time must be after start_time")
	}

	maxRange := time.Duration(limits.MaxTimeRangeMinutes) * time.Minute
	if end.Sub(start) > maxRange {
		return time.Time{}, time.Time{}, fmt.Errorf("time range exceeds max allowed %s", maxRange)
	}
	return start, end, nil
}

func ParseCenterTime(value string) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, errors.New("center_time is required")
	}
	center, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		center, err = time.Parse(time.RFC3339, value)
		if err != nil {
			return time.Time{}, fmt.Errorf("invalid center_time: %w", err)
		}
	}
	return center, nil
}

func Limit(value, defaultValue, maxValue int) (int, error) {
	if value <= 0 {
		return defaultValue, nil
	}
	if value > maxValue {
		return 0, fmt.Errorf("value exceeds max allowed %d", maxValue)
	}
	return value, nil
}

func Levels(values []string) ([]string, error) {
	if len(values) == 0 {
		return nil, nil
	}

	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, item := range values {
		item = strings.ToUpper(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if !slices.Contains(allowedLevels, item) {
			return nil, fmt.Errorf("level only supports %s", strings.Join(allowedLevels, "/"))
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out, nil
}

func SingleLevel(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	return Levels([]string{value})
}

func RequireSearchCondition(values ...string) error {
	for _, item := range values {
		if strings.TrimSpace(item) != "" {
			return nil
		}
	}
	return errors.New("at least one precise filter must be provided")
}

func Keyword(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	if len([]rune(value)) < 3 {
		return "", errors.New("keyword must contain at least 3 characters")
	}
	return value, nil
}

func Interval(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "1m", nil
	}
	if !slices.Contains(allowedIntervals, value) {
		return "", fmt.Errorf("interval only supports %s", strings.Join(allowedIntervals, "/"))
	}
	return value, nil
}

func TimelineGroup(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "log.level", nil
	}
	if !slices.Contains(allowedTimelineGroups, value) {
		return "", fmt.Errorf("group_by only supports %s", strings.Join(allowedTimelineGroups, ", "))
	}
	return value, nil
}

func KeywordGroup(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "service.name", nil
	}
	if !slices.Contains(allowedKeywordGroups, value) {
		return "", fmt.Errorf("group_by only supports %s", strings.Join(allowedKeywordGroups, ", "))
	}
	return value, nil
}
