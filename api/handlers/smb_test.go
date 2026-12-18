package handlers

import (
	"testing"
)

func TestValidateSMBConfigValue(t *testing.T) {
	tests := []struct {
		name      string
		field     string
		value     string
		wantError bool
	}{
		{name: "valid workgroup", field: "workgroup", value: "WORKGROUP", wantError: false},
		{name: "rejects newline injection", field: "workgroup", value: "WORK\nGROUP", wantError: true},
		{name: "rejects carriage return injection", field: "workgroup", value: "WORK\rGROUP", wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateSMBConfigValue(tt.field, tt.value)
			if tt.wantError && err == nil {
				t.Fatalf("validateSMBConfigValue(%q, %q) = nil, want error", tt.field, tt.value)
			}
			if !tt.wantError && err != nil {
				t.Fatalf("validateSMBConfigValue(%q, %q) unexpected error: %v", tt.field, tt.value, err)
			}
		})
	}
}
