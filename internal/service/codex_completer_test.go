package service

import (
	"encoding/json"
	"testing"

	"xtokenhub/internal/model"
)

func TestInternalCompletionBodyForSupportedProtocols(t *testing.T) {
	tests := []struct {
		protocol model.Protocol
		key      string
	}{
		{model.ProtocolResponses, "input"},
		{model.ProtocolChatCompletions, "messages"},
		{model.ProtocolMessages, "messages"},
	}
	for _, tt := range tests {
		t.Run(string(tt.protocol), func(t *testing.T) {
			body, err := internalCompletionBody(tt.protocol, "hy4-flash", "research")
			if err != nil {
				t.Fatalf("internalCompletionBody: %v", err)
			}
			var payload map[string]any
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			if payload["model"] != "hy4-flash" {
				t.Fatalf("model = %#v", payload["model"])
			}
			if _, ok := payload[tt.key]; !ok {
				t.Fatalf("payload missing %q: %s", tt.key, body)
			}
		})
	}
}
