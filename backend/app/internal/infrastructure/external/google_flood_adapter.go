package external

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type GoogleFloodAdapter struct {
	apiKey  string
	baseURL string
	client  *http.Client
}

func NewGoogleFloodAdapter(apiKey string) *GoogleFloodAdapter {
	return &GoogleFloodAdapter{
		apiKey:  apiKey,
		baseURL: "https://floodhub.googleapis.com/v1",
		// A stalled upstream must never hang the poller goroutine forever.
		client: &http.Client{Timeout: 15 * time.Second},
	}
}

type floodResponse struct {
	FloodStatus string `json:"floodStatus"`
}

func (g *GoogleFloodAdapter) GetFloodRisk(lat, lng float64) (float64, error) {
	status, err := g.GetGaugeStatus(lat, lng)
	if err != nil {
		return 0, err
	}
	return mapStatusToRisk(status), nil
}

// GetGaugeStatus returns the raw Flood Hub status string ("NORMAL", "WATCH",
// "WARNING", "EXTREME") for the gauge nearest (lat, lng). Used by
// floodhub.Poller to decide flood zone severity, not just a risk score.
//
// NOTE: this endpoint shape (GET /v1/gauges?lat&lng -> {floodStatus}) hasn't
// been verified against a real API key/response yet — double-check against the
// actual Flood Hub API docs once a key is available.
//
// The API key is sent in a header, never in the URL, so it cannot leak through
// request URLs that appear in error messages and logs.
func (g *GoogleFloodAdapter) GetGaugeStatus(lat, lng float64) (string, error) {
	q := url.Values{}
	q.Set("lat", fmt.Sprintf("%f", lat))
	q.Set("lng", fmt.Sprintf("%f", lng))
	endpoint := g.baseURL + "/gauges?" + q.Encode()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("flood hub request could not be built")
	}
	req.Header.Set("X-Goog-Api-Key", g.apiKey)

	resp, err := g.client.Do(req)
	if err != nil {
		// url.Error embeds the URL; report only the underlying cause.
		if ue, ok := err.(*url.Error); ok {
			err = ue.Err
		}
		return "", fmt.Errorf("flood hub request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("flood hub request failed: status %d", resp.StatusCode)
	}

	var result floodResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return "", fmt.Errorf("flood hub response could not be read: %w", err)
	}
	return result.FloodStatus, nil
}

func mapStatusToRisk(status string) float64 {
	switch status {
	case "NORMAL":
		return 0.0
	case "WATCH":
		return 0.3
	case "WARNING":
		return 0.7
	case "EXTREME":
		return 1.0
	default:
		return 0.5
	}
}
