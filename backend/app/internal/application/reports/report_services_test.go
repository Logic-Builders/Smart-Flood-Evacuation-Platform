package reports

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
	"github.com/logicbuilders/flood-evacuation-backend/internal/infrastructure/repositories"
)

func newService() (*ReportService, *repositories.MockReportRepository) {
	repo := repositories.NewMockReportRepository()
	return NewReportService(repo), repo
}

func submit(t *testing.T, s *ReportService) *domain.HazardReport {
	t.Helper()
	r, err := s.SubmitReport(domain.AnonymousReporterID, 7.3, 81.67, domain.ReportTypeBlockedRoad, 4, "tree down")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSubmitValidatesInput(t *testing.T) {
	s, _ := newService()
	cases := []struct {
		name string
		call func() error
	}{
		{"severity 0", func() error {
			_, err := s.SubmitReport(uuid.New(), 7, 81, domain.ReportTypeBlockedRoad, 0, "")
			return err
		}},
		{"severity 6", func() error {
			_, err := s.SubmitReport(uuid.New(), 7, 81, domain.ReportTypeBlockedRoad, 6, "")
			return err
		}},
		{"bad lat", func() error {
			_, err := s.SubmitReport(uuid.New(), 95, 81, domain.ReportTypeBlockedRoad, 3, "")
			return err
		}},
		{"bad type", func() error {
			_, err := s.SubmitReport(uuid.New(), 7, 81, domain.ReportType("NOPE"), 3, "")
			return err
		}},
		{"description too long", func() error {
			_, err := s.SubmitReport(uuid.New(), 7, 81, domain.ReportTypeBlockedRoad, 3, strings.Repeat("x", MaxDescriptionLength+1))
			return err
		}},
	}
	for _, tc := range cases {
		var ve *ValidationError
		if err := tc.call(); !errors.As(err, &ve) {
			t.Errorf("%s: expected a ValidationError, got %v", tc.name, err)
		}
	}
}

func TestApprovedReportBecomesActiveAndRestartsItsLifetime(t *testing.T) {
	s, repo := newService()
	r := submit(t, s)

	// pretend the report waited 5 hours for review: it would already be expired
	stale, _ := repo.GetByID(r.ID)
	stale.ExpiresAt = time.Now().Add(-2 * time.Hour)
	_ = repo.Save(stale)

	changes := 0
	s.SetChangeHook(func() { changes++ })

	if err := s.ApproveReport(r.ID); err != nil {
		t.Fatal(err)
	}
	active, _ := s.GetActiveReports()
	if len(active) != 1 {
		t.Fatalf("an approved report must be active even if it waited for review, got %d", len(active))
	}
	if time.Until(active[0].ExpiresAt) < domain.DefaultTTL-time.Minute {
		t.Fatalf("lifetime should restart at approval, expires in %v", time.Until(active[0].ExpiresAt))
	}
	if changes != 1 {
		t.Fatalf("change hook should fire once, fired %d", changes)
	}
}

func TestStateTransitionsAreGuarded(t *testing.T) {
	s, _ := newService()
	r := submit(t, s)

	if err := s.ArchiveReport(r.ID); !errors.Is(err, repositories.ErrConflict) {
		t.Fatalf("archiving a pending report must conflict, got %v", err)
	}
	if err := s.RejectReport(r.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.ApproveReport(r.ID); !errors.Is(err, repositories.ErrConflict) {
		t.Fatalf("approving a rejected report must conflict, got %v", err)
	}
	if err := s.ApproveReport(uuid.New()); !errors.Is(err, repositories.ErrNotFound) {
		t.Fatalf("unknown report must be not found, got %v", err)
	}
}

func TestArchiveRemovesAnApprovedReportFromRouting(t *testing.T) {
	s, _ := newService()
	r := submit(t, s)
	if err := s.ApproveReport(r.ID); err != nil {
		t.Fatal(err)
	}
	changes := 0
	s.SetChangeHook(func() { changes++ })
	if err := s.ArchiveReport(r.ID); err != nil {
		t.Fatal(err)
	}
	if active, _ := s.GetActiveReports(); len(active) != 0 {
		t.Fatalf("archived report must stop being active, got %d active", len(active))
	}
	if changes != 1 {
		t.Fatalf("change hook should fire on archive, fired %d", changes)
	}
}
