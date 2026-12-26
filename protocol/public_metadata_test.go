package protocol

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestWithPublicSourceMetadataPreservesPrivateEnvelope(t *testing.T) {
	started := time.Date(2026, 12, 26, 3, 0, 0, 0, time.UTC)
	got, err := WithPublicSourceMetadata(json.RawMessage(`{"channel":"stable-id","bno":"123","quality":"best"}`), PublicSourceMetadata{
		ChannelID: "stable-id", ChannelName: "Stable Channel", Title: "A title", Category: "Games", Access: "age_restricted", StartedAt: &started,
	})
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(got, &root); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"channel": "stable-id", "bno": "123", "quality": "best"} {
		var value string
		if err := json.Unmarshal(root[key], &value); err != nil || value != want {
			t.Fatalf("private field %q changed: %q (%v)", key, value, err)
		}
	}
	var public PublicSourceMetadata
	if err := json.Unmarshal(root[PublicSourceMetadataKey], &public); err != nil {
		t.Fatal(err)
	}
	if public.ChannelID != "stable-id" || public.ChannelName != "Stable Channel" || public.Title != "A title" || public.Category != "Games" || public.Access != "age_restricted" || public.StartedAt == nil || !public.StartedAt.Equal(started) {
		t.Fatalf("unexpected public projection: %#v", public)
	}
}

func TestWithPublicSourceMetadataRejectsUnsafeOrAmbiguousInput(t *testing.T) {
	zero := time.Time{}
	cases := []struct {
		name    string
		private json.RawMessage
		public  PublicSourceMetadata
	}{
		{name: "missing channel ID", private: json.RawMessage(`{}`), public: PublicSourceMetadata{}},
		{name: "invalid channel ID", private: json.RawMessage(`{}`), public: PublicSourceMetadata{ChannelID: "bad/id"}},
		{name: "unapproved access", private: json.RawMessage(`{}`), public: PublicSourceMetadata{ChannelID: "channel", Access: "subscriber"}},
		{name: "unsafe display text", private: json.RawMessage(`{}`), public: PublicSourceMetadata{ChannelID: "channel", Title: "https://example.invalid"}},
		{name: "control character", private: json.RawMessage(`{}`), public: PublicSourceMetadata{ChannelID: "channel", Title: "bad\u0000title"}},
		{name: "zero timestamp", private: json.RawMessage(`{}`), public: PublicSourceMetadata{ChannelID: "channel", StartedAt: &zero}},
		{name: "private nonobject", private: json.RawMessage(`[]`), public: PublicSourceMetadata{ChannelID: "channel"}},
		{name: "invalid private JSON", private: json.RawMessage(`{"x":`), public: PublicSourceMetadata{ChannelID: "channel"}},
		{name: "duplicate projection", private: json.RawMessage(`{"integrated_recorder_public_v1":{"channel_id":"old"}}`), public: PublicSourceMetadata{ChannelID: "channel"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := WithPublicSourceMetadata(tc.private, tc.public); err == nil {
				t.Fatal("invalid or ambiguous metadata accepted")
			}
		})
	}
	if _, err := WithPublicSourceMetadata(nil, PublicSourceMetadata{ChannelID: "channel"}); err != nil {
		t.Fatalf("empty private metadata should be supported: %v", err)
	}
	if _, err := WithPublicSourceMetadata(json.RawMessage(strings.TrimSpace(` { "channel": "stable" } `)), PublicSourceMetadata{ChannelID: "channel"}); err != nil {
		t.Fatalf("whitespace in private metadata should be supported: %v", err)
	}
}
