package redact

import (
	"fmt"
	"regexp"
	"strings"
)

var sensitiveKey = regexp.MustCompile(`(?i)(password|passwd|pwd|token|secret|authorization|cookie|api[_-]?key|access[_-]?token|refresh[_-]?token)`)
var emailPattern = regexp.MustCompile(`(?i)[A-Z0-9._%+\-]+@[A-Z0-9.\-]+\.[A-Z]{2,}`)
var mobilePattern = regexp.MustCompile(`\b1[3-9]\d{9}\b`)
var idCardPattern = regexp.MustCompile(`\b(?:\d{15}|\d{17}[\dXx])\b`)

type replacer struct {
	pattern *regexp.Regexp
	mask    string
}

type Redactor struct {
	enabled   bool
	patterns  []replacer
	maskValue string
}

func New(enabled bool, patterns []string) (*Redactor, error) {
	compiled := make([]replacer, 0, len(patterns)+3)
	for _, pattern := range patterns {
		if strings.TrimSpace(pattern) == "" {
			continue
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("invalid redaction pattern %q: %w", pattern, err)
		}
		compiled = append(compiled, replacer{pattern: re, mask: `${1}******`})
	}

	return &Redactor{
		enabled:   enabled,
		patterns:  compiled,
		maskValue: "******",
	}, nil
}

func (r *Redactor) String(value string) string {
	if !r.enabled || value == "" {
		return value
	}

	redacted := value
	for _, item := range r.patterns {
		redacted = item.pattern.ReplaceAllString(redacted, item.mask)
	}
	redacted = emailPattern.ReplaceAllString(redacted, "<EMAIL>")
	redacted = mobilePattern.ReplaceAllString(redacted, "<MOBILE>")
	redacted = idCardPattern.ReplaceAllString(redacted, "<IDCARD>")
	return redacted
}

func (r *Redactor) Any(value any) any {
	if !r.enabled {
		return value
	}

	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			if sensitiveKey.MatchString(key) {
				out[key] = r.maskValue
				continue
			}
			out[key] = r.Any(item)
		}
		return out
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, r.Any(item))
		}
		return out
	case []string:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			out = append(out, r.String(item))
		}
		return out
	case string:
		return r.String(typed)
	default:
		return value
	}
}
