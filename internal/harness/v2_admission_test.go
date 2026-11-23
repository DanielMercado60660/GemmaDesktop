package harness

import "testing"

// Development grading is exclusive with every other harness operation: it
// refuses to start beside an active job, so a v2 batch must not start beside it.
func TestV2AdvanceRefusedWhileDevelopmentGradingIsActive(t *testing.T) {
	m, a, _, calls := managerForV2(t)
	r, err := m.CreateDiagnosticV2(DiagnosticRequest{PackID: "test-v2", TaskIDs: []string{"development"}, ArmIDs: []string{a.ID}, Repeats: 1})
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.developmentGradeCancel, m.developmentGradeExperimentID = func() {}, "graded-experiment"
	m.mu.Unlock()
	_, err = m.AdvanceRunV2(r.ID, BatchLimits{MaxAttempts: 1})
	m.mu.Lock()
	m.developmentGradeCancel, m.developmentGradeExperimentID = nil, ""
	m.mu.Unlock()
	waitIdle(t, m)
	if err == nil {
		t.Fatal("solver batch was admitted while development grading was active")
	}
	saved, err := m.GetRunV2(r.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Status != "ready" || len(saved.BatchIDs) != 0 || calls.Load() != 0 {
		t.Fatal("refused batch left effects", saved.Status, saved.BatchIDs, calls.Load())
	}
}
