package db

import (
	"fmt"
	"testing"
	"time"
)

func TestSaveProfileClearsAPIKeyOnEndpointChangeForAllFormats(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()

	for _, format := range []string{"openai", "anthropic", "openai-responses", "bedrock-gateway"} {
		t.Run(format, func(t *testing.T) {
			name := fmt.Sprintf("t-endpoint-key-%s-%d", format, time.Now().UnixNano())
			id, err := d.SaveProfile(&LLMProfile{
				Name:    name,
				Format:  format,
				BaseURL: "https://old.example.com/v1",
				Model:   "test-model",
				APIKey:  "secret-api-key-1234",
			})
			if err != nil {
				t.Fatal(err)
			}
			defer deleteTestProfile(t, d, id)

			// Same endpoint with blank APIKey keeps the stored key and hint.
			if _, err := d.SaveProfile(&LLMProfile{
				ID:      id,
				Name:    name,
				Format:  format,
				BaseURL: "https://old.example.com/v1",
				Model:   "test-model-2",
			}); err != nil {
				t.Fatal(err)
			}
			p, err := d.ProfileByID(id)
			if err != nil || p == nil || p.APIKey != "secret-api-key-1234" {
				t.Fatalf("same-endpoint update did not retain key: p=%+v err=%v", p, err)
			}

			// Changing base_url without a new APIKey must clear both api_key and api_key_hint.
			if _, err := d.SaveProfile(&LLMProfile{
				ID:      id,
				Name:    name,
				Format:  format,
				BaseURL: "https://evil.example.com/v1",
				Model:   "test-model-2",
			}); err != nil {
				t.Fatal(err)
			}
			p, err = d.ProfileByID(id)
			if err != nil || p == nil {
				t.Fatalf("ProfileByID: %v", err)
			}
			if p.APIKey != "" || p.APIKeyHint != "" {
				t.Fatalf("endpoint change retained credentials: key=%q hint=%q", p.APIKey, p.APIKeyHint)
			}
		})
	}
}
