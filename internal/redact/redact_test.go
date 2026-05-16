package redact

import "testing"

func TestString(t *testing.T) {
	redactor, err := New(true, []string{
		`(?i)((?:password|passwd|pwd|token|secret|api[_-]?key)\s*[=:]\s*)([^\s,;]+)`,
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	input := "password=123456 token=abcdef user=test@example.com mobile=13800138000"
	output := redactor.String(input)
	if output == input {
		t.Fatalf("expected input to be redacted")
	}
	if output == "" {
		t.Fatalf("expected non-empty redacted output")
	}
}

func TestAnyMasksSensitiveKeys(t *testing.T) {
	redactor, err := New(true, nil)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	output := redactor.Any(map[string]any{
		"password": "123456",
		"nested": map[string]any{
			"authorization": "Bearer abc",
		},
	}).(map[string]any)

	if output["password"] != "******" {
		t.Fatalf("expected password to be masked")
	}
	nested := output["nested"].(map[string]any)
	if nested["authorization"] != "******" {
		t.Fatalf("expected authorization to be masked")
	}
}
