// Package support is what the gradebook's queries share.
package support

import (
	"context"
	"time"

	"quizzivy/internal/modules/gradebook/application/ports"
	"quizzivy/internal/modules/gradebook/domain"
)

// Service holds the repository, the clock and the profile zones (nil: every
// account is read in domain.DefaultZone).
type Service struct {
	Repo  domain.Repository
	Now   func() time.Time
	Zones ports.Zones
	// ExportCaps bound an export; zero means domain.DefaultExportCaps.
	ExportCaps domain.ExportCaps
}

// Caps are the export's caps.
func (s *Service) Caps() domain.ExportCaps {
	if s.ExportCaps == (domain.ExportCaps{}) {
		return domain.DefaultExportCaps
	}
	return s.ExportCaps
}

// ZoneOf is the zone userID's dates are read in, a valid location's name.
func (s *Service) ZoneOf(ctx context.Context, userID string) (string, error) {
	if s.Zones == nil || userID == "" {
		return domain.DefaultZone, nil
	}
	zone, err := s.Zones.ZoneOf(ctx, userID)
	if err != nil {
		return "", err
	}
	if zone == "" || zone == "Local" {
		return domain.DefaultZone, nil
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return domain.DefaultZone, nil
	}
	return zone, nil
}

// Today is the calendar day of now in zone, at midnight UTC, as terms hold
// their days.
func (s *Service) Today(zone string) time.Time {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	y, m, d := s.Now().In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
