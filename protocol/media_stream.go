package protocol

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
)

// MaxMediaReadBytes bounds the original wire bytes returned by one media.read.
const MaxMediaReadBytes = 256 << 10

var streamRefPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)
var streamTrackIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

const MaxAdditionalStreams = 7

func validTrackURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.Opaque == ""
}

// ValidateAdditionalStreams checks the bounded, independent locators of a
// multi-track stream. The primary track is implicitly named "main".
func ValidateAdditionalStreams(m MediaSource) error {
	if m.AdditionalStreams != nil && m.Type != "stream" {
		return fmt.Errorf("additional streams require stream type")
	}
	if len(m.AdditionalStreams) == 0 {
		return nil
	}
	if m.Type != "stream" || len(m.AdditionalStreams) > MaxAdditionalStreams ||
		(m.ManifestURL == "") == (m.StreamRef == "") {
		return fmt.Errorf("invalid additional streams")
	}
	producer := m.StreamRef != ""
	primary := m.ManifestURL
	if producer {
		primary = m.StreamRef
		if !ValidStreamRef("stream", primary) {
			return fmt.Errorf("invalid primary stream reference")
		}
	} else if !validTrackURL(primary) {
		return fmt.Errorf("invalid primary stream URL")
	}
	ids := map[string]bool{"main": true}
	locators := map[string]bool{primary: true}
	for _, track := range m.AdditionalStreams {
		if !streamTrackIDPattern.MatchString(track.TrackID) || ids[track.TrackID] ||
			(track.URL == "") == (track.StreamRef == "") {
			return fmt.Errorf("invalid stream track")
		}
		locator := track.URL
		if producer {
			if track.URL != "" || !ValidStreamRef("stream", track.StreamRef) {
				return fmt.Errorf("invalid stream track reference")
			}
			locator = track.StreamRef
		} else if track.StreamRef != "" || !validTrackURL(track.URL) {
			return fmt.Errorf("invalid stream track URL")
		}
		if locators[locator] {
			return fmt.Errorf("duplicate stream track locator")
		}
		ids[track.TrackID], locators[locator] = true, true
	}
	return nil
}

// ValidStreamRef checks an opaque, non-URL producer reference. The reference
// must be usable by a fresh instance of the same adapter.
func ValidStreamRef(mediaType, ref string) bool {
	return (mediaType == "stream" || mediaType == "packet_stream" || mediaType == "mpegts") &&
		len(ref) <= 4096 && streamRefPattern.MatchString(ref)
}

type MediaOpenParams struct {
	Type          string                     `json:"type"`
	StreamRef     string                     `json:"stream_ref"`
	Resource      *ResourceRef               `json:"resource,omitempty"`
	Configuration map[string]json.RawMessage `json:"configuration,omitempty"`
	Secrets       map[string]string          `json:"secrets,omitempty"`
	State         []StateDocument            `json:"state,omitempty"`
}

type MediaOpenResult struct {
	Ready bool `json:"ready"`
}

// Offset counts original bytes, including RFC 4571 packet length prefixes.
type MediaReadParams struct {
	Offset uint64 `json:"offset"`
	Limit  int    `json:"limit"`
}

type MediaReadResult struct {
	Offset uint64 `json:"offset"`
	Data   []byte `json:"data,omitempty"`
	EOF    bool   `json:"eof"`
}
