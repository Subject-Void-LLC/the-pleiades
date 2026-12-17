// Package catalyst_test: a Catalyst Center record's plaintext credential flag.
package catalyst_test

import (
	"strings"
	"testing"

	"github.com/Subject-Void-LLC/the-pleiades/internal/inventory/devices/catalyst"
	"github.com/Subject-Void-LLC/the-pleiades/internal/inventory/record"
	"github.com/Subject-Void-LLC/the-pleiades/pkg/inventory"
)

// TestNewCenter_PlaintextCredentialsOnlyByAnExplicitTrue: an http:// controller
// is signed in to only when its record says true, and a value that is not a
// bool is refused rather than read as either.
func TestNewCenter_PlaintextCredentialsOnlyByAnExplicitTrue(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		set     bool
		want    bool
		wantErr string
	}{
		{name: "absent", want: false},
		{name: "true", value: true, set: true, want: true},
		{name: "false", value: false, set: true, want: false},
		{name: "a string", value: "true", set: true, wantErr: "must be true or false"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			props := map[string]inventory.PropertyValue{"host": "cc.example.test"}
			if tt.set {
				props["http_allow_plaintext_credentials"] = tt.value
			}
			item, err := catalyst.NewCenter(record.Record{ID: "t1", Name: "t1", Type: "catalyst_center", Properties: props})
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("NewCenter: %v", err)
			}
			if got := item.(*catalyst.Center).CatalystAllowPlaintextCredentials(); got != tt.want {
				t.Errorf("CatalystAllowPlaintextCredentials() = %v, want %v", got, tt.want)
			}
		})
	}
}
