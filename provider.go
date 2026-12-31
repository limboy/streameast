package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// P2PSettings configures optional WebRTC P2P segment sharing in the built-in player.
type P2PSettings struct {
	Enabled  bool     `json:"enabled"`
	Trackers []string `json:"trackers,omitempty"`
}

// StreamSource describes a resolved media stream for the built-in player.
type StreamSource struct {
	URL      string   `json:"url"`
	Title    string   `json:"title"`
	Type     string   `json:"type"` // "hls" or "direct"
	P2P      bool     `json:"p2p"`
	Trackers []string `json:"trackers,omitempty"`
}

// StreamProvider resolves a playable stream source for an NBA game.
type StreamProvider interface {
	ID() string
	Name() string
	Resolve(ctx context.Context, game Game) (*StreamSource, bool)
}

// CustomURLProvider resolves user-supplied stream URLs saved in settings.
type CustomURLProvider struct {
	Lookup func() (streams map[string]string, p2p P2PSettings)
}

func (p *CustomURLProvider) ID() string   { return "custom" }
func (p *CustomURLProvider) Name() string { return "Custom Stream URL" }

func (p *CustomURLProvider) Resolve(_ context.Context, game Game) (*StreamSource, bool) {
	var (
		streams map[string]string
		p2p     P2PSettings
	)
	if p.Lookup != nil {
		streams, p2p = p.Lookup()
	}
	rawURL := strings.TrimSpace(game.StreamURL)
	if rawURL == "" && streams != nil {
		rawURL = strings.TrimSpace(streams[game.key()])
		if rawURL == "" && game.ID != "" {
			rawURL = strings.TrimSpace(streams[game.ID])
		}
	}
	if rawURL == "" {
		return nil, false
	}
	normalized, err := validateStreamURL(rawURL)
	if err != nil {
		return nil, false
	}
	title := game.Title()
	if strings.TrimSpace(game.Away.Name) != "" && strings.TrimSpace(game.Home.Name) != "" {
		title = game.Away.Name + " @ " + game.Home.Name
	}
	return &StreamSource{
		URL:      normalized,
		Title:    cmp.Or(strings.TrimSpace(title), "Stream Player"),
		Type:     detectStreamType(normalized),
		P2P:      p2p.Enabled,
		Trackers: slices.Clone(p2p.Trackers),
	}, true
}

// validateStreamURL accepts only http:// and https:// stream URLs with a host.
func validateStreamURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("stream URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return "", errors.New("stream URL must be a valid http:// or https:// URL")
	}
	return u.String(), nil
}

// validateTrackers validates optional WebSocket tracker URLs for P2P signaling.
func validateTrackers(trackers []string) ([]string, error) {
	var cleaned []string
	for _, raw := range trackers {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		u, err := url.Parse(trimmed)
		if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Hostname() == "" {
			return nil, fmt.Errorf("tracker %q must be a valid ws:// or wss:// URL", trimmed)
		}
		norm := u.String()
		if !slices.Contains(cleaned, norm) {
			cleaned = append(cleaned, norm)
		}
	}
	return cleaned, nil
}

// detectStreamType classifies a URL as HLS (.m3u8/.m3u) or direct media.
func detectStreamType(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "direct"
	}
	lowerPath := strings.ToLower(u.Path)
	if strings.HasSuffix(lowerPath, ".m3u8") || strings.HasSuffix(lowerPath, ".m3u") {
		return "hls"
	}
	if strings.Contains(strings.ToLower(u.RawQuery), ".m3u8") {
		return "hls"
	}
	return "direct"
}
