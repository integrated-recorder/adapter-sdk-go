package protocol

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// PublicSourceMetadataKey is the opt-in v1 public projection key inside
// MediaSource.Metadata. Fields outside this projection remain adapter-private.
const PublicSourceMetadataKey = "integrated_recorder_public_v1"

var publicSourceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)

// PublicSourceMetadata contains only stable, safe-to-display channel metadata.
// Set it explicitly when constructing a MediaSource. It is not required by the
// protocol and does not replace an adapter's private metadata envelope.
type PublicSourceMetadata struct {
	ChannelID   string     `json:"channel_id"`
	ChannelName string     `json:"channel_name,omitempty"`
	Title       string     `json:"title,omitempty"`
	Category    string     `json:"category,omitempty"`
	Access      string     `json:"access,omitempty"`
	StartedAt   *time.Time `json:"started_at,omitempty"`
}

// WithPublicSourceMetadata merges the opt-in public projection into an
// adapter-private JSON object. The private fields are retained, and an
// existing public projection is rejected so callers cannot silently replace
// metadata owned by another component.
func WithPublicSourceMetadata(private json.RawMessage, public PublicSourceMetadata) (json.RawMessage, error) {
	if !publicSourceIDPattern.MatchString(public.ChannelID) {
		return nil, errors.New("public source channel_id is invalid")
	}
	if !validPublicText(public.ChannelName, 512) || !validPublicText(public.Title, 4<<10) || !validPublicText(public.Category, 512) {
		return nil, errors.New("public source display text is invalid")
	}
	if public.Access != "" && public.Access != "public" && public.Access != "age_restricted" {
		return nil, errors.New("public source access is invalid")
	}
	if public.StartedAt != nil && (public.StartedAt.IsZero() || public.StartedAt.Year() < 1 || public.StartedAt.Year() > 9999) {
		return nil, errors.New("public source started_at is invalid")
	}
	fields := make(map[string]json.RawMessage)
	if len(private) > 0 {
		if err := DecodeObject(private, &fields); err != nil {
			return nil, errors.New("private source metadata must be a JSON object")
		}
	}
	if _, exists := fields[PublicSourceMetadataKey]; exists {
		return nil, errors.New("private source metadata already contains the public projection")
	}
	encoded, err := json.Marshal(public)
	if err != nil {
		return nil, errors.New("public source metadata could not be encoded")
	}
	fields[PublicSourceMetadataKey] = encoded
	result, err := json.Marshal(fields)
	if err != nil {
		return nil, errors.New("source metadata could not be encoded")
	}
	return result, nil
}

func validPublicText(value string, maximum int) bool {
	if len(value) > maximum || !utf8.ValidString(value) || strings.Contains(value, "://") || strings.ContainsAny(value, "\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069") {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
