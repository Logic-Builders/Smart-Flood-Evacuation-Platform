package repositories

import (
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/logicbuilders/flood-evacuation-backend/internal/domain"
)

// MockReportRepository is an in-memory ReportRepository used by tests. It is
// safe for concurrent use.
type MockReportRepository struct {
	mu      sync.Mutex
	reports map[uuid.UUID]*domain.HazardReport
}

func NewMockReportRepository() *MockReportRepository {
	return &MockReportRepository{
		reports: make(map[uuid.UUID]*domain.HazardReport),
	}
}

func (m *MockReportRepository) Save(report *domain.HazardReport) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *report
	m.reports[report.ID] = &c
	return nil
}

func (m *MockReportRepository) GetByID(id uuid.UUID) (*domain.HazardReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	report, exists := m.reports[id]
	if !exists {
		return nil, fmt.Errorf("report %s: %w", id, ErrNotFound)
	}
	c := *report
	return &c, nil
}

func (m *MockReportRepository) GetPending() ([]*domain.HazardReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var pending []*domain.HazardReport
	for _, r := range m.reports {
		if r.ValidationStatus == domain.StatusPending {
			c := *r
			pending = append(pending, &c)
		}
	}
	return pending, nil
}

func (m *MockReportRepository) GetActive() ([]*domain.HazardReport, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var active []*domain.HazardReport
	for _, r := range m.reports {
		if r.IsActive() {
			c := *r
			active = append(active, &c)
		}
	}
	return active, nil
}

func (m *MockReportRepository) transition(id uuid.UUID, from, to domain.ValidationStatus, expiresAt *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, exists := m.reports[id]
	if !exists {
		return fmt.Errorf("report %s: %w", id, ErrNotFound)
	}
	if r.ValidationStatus != from {
		return fmt.Errorf("report is %s, expected %s: %w", r.ValidationStatus, from, ErrConflict)
	}
	r.ValidationStatus = to
	if expiresAt != nil {
		r.ExpiresAt = *expiresAt
	}
	return nil
}

func (m *MockReportRepository) Approve(id uuid.UUID, expiresAt time.Time) error {
	return m.transition(id, domain.StatusPending, domain.StatusApproved, &expiresAt)
}

func (m *MockReportRepository) Reject(id uuid.UUID) error {
	return m.transition(id, domain.StatusPending, domain.StatusRejected, nil)
}

func (m *MockReportRepository) Archive(id uuid.UUID) error {
	return m.transition(id, domain.StatusApproved, domain.StatusArchived, nil)
}
