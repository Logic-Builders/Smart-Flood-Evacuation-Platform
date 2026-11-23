// Package floodhub auto-predicts flood zones from Google Flood Hub gauge
// data. It only runs when config.FloodHubAPIKey is set (see cmd/api/main.go)
// — with no key, the system behaves exactly as it does today: flood zones
// stay manual-only. This has NOT been tested against the real Flood Hub API
// (no key was available while building it) — verify WatchPoints have actual
// gauge coverage and that GoogleFloodAdapter's request/response shape
// matches the real API before relying on it.
package floodhub

import (
	"context"
	"log"
	"time"

	"github.com/logicbuilders/flood-evacuation-backend/internal/application/floodzones"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/external"
)

// WatchPoint is a location the poller checks on every cycle. Replace these
// placeholders with real gauge locations relevant to your deployment —
// there's no way to discover them programmatically without an API key.
var WatchPoints = []WatchPoint{
	{GaugeID: "FLOODHUB-AMPARA-01", Label: "Ampara Watch Point", Lat: 7.2833, Lng: 81.6667, RadiusKM: 8},
	{GaugeID: "FLOODHUB-GALOYA-01", Label: "Gal Oya Watch Point", Lat: 7.2833, Lng: 81.5667, RadiusKM: 10},
}

type WatchPoint struct {
	GaugeID  string
	Label    string
	Lat, Lng float64
	RadiusKM float64
}

const defaultPollInterval = 15 * time.Minute

type Poller struct {
	adapter      *external.GoogleFloodAdapter
	zoneService  *floodzones.FloodZoneService
	watchPoints  []WatchPoint
	pollInterval time.Duration
}

func NewPoller(adapter *external.GoogleFloodAdapter, zoneService *floodzones.FloodZoneService) *Poller {
	return &Poller{
		adapter:      adapter,
		zoneService:  zoneService,
		watchPoints:  WatchPoints,
		pollInterval: defaultPollInterval,
	}
}

// Run blocks, polling on a ticker until ctx is cancelled. Call it in its own
// goroutine (go poller.Run(ctx)) — it never panics the caller (each cycle is
// recovered individually).
func (p *Poller) Run(ctx context.Context) {
	log.Printf("[floodhub] poller starting — %d watch point(s), every %s", len(p.watchPoints), p.pollInterval)
	p.pollOnce()
	ticker := time.NewTicker(p.pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.pollOnce()
		}
	}
}

func (p *Poller) pollOnce() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[floodhub] poll cycle panicked (recovered): %v", r)
		}
	}()
	for _, wp := range p.watchPoints {
		p.pollWatchPoint(wp)
	}
}

func (p *Poller) pollWatchPoint(wp WatchPoint) {
	status, err := p.adapter.GetGaugeStatus(wp.Lat, wp.Lng)
	if err != nil {
		log.Printf("[floodhub] %s: failed to fetch gauge status: %v", wp.GaugeID, err)
		return
	}

	// SyncGauge creates, updates in place or clears the gauge's zone as needed.
	// If the database is unreachable it returns an error and does nothing, so a
	// database blip can neither duplicate a zone nor wrongly clear one.
	action, changed, err := p.zoneService.SyncGauge(wp.GaugeID, wp.Label, domain.FloodSeverity(status), wp.Lat, wp.Lng, wp.RadiusKM)
	if err != nil {
		log.Printf("[floodhub] %s: status %q not applied: %v", wp.GaugeID, status, err)
		return
	}
	log.Printf("[floodhub] %s: status %s: %s (%d road(s) changed)", wp.GaugeID, status, action, changed)
}
