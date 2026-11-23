package harness

import (
	"context"
	"errors"
	"testing"
)

func completedExperimentForEvaluation(t *testing.T, m *Manager, s Spec) Experiment {
	t.Helper()
	x, e := m.Start(s, Content{}, Author{})
	if e != nil {
		t.Fatal(e)
	}
	x.Status = "completed"
	x.CandidateID = x.Spec.BaseRevisionID
	if e = m.put("experiment", x); e != nil {
		t.Fatal(e)
	}
	return x
}

// A refusal that is knowable at admission must not spend the single-use
// held-out exposure or the candidate's only evaluation.
func TestStartEvaluationRefusedByDevelopmentGradingKeepsHeldoutUnexposed(t *testing.T) {
	m, s, _ := testManager(t)
	m.config.Grade = func(context.Context, Task, Trial) (Grade, error) { return Grade{}, errors.New("test stop") }
	x := completedExperimentForEvaluation(t, m, s)
	m.mu.Lock()
	m.developmentGradeCancel, m.developmentGradeExperimentID = func() {}, "another-experiment"
	m.mu.Unlock()
	_, e := m.StartEvaluation(x.ID)
	m.mu.Lock()
	m.developmentGradeCancel, m.developmentGradeExperimentID = nil, ""
	m.mu.Unlock()
	if e == nil {
		t.Fatal("evaluation was admitted while development grading was active")
	}
	exposures, e := m.config.Store.List("harness_exposure")
	if e != nil {
		t.Fatal(e)
	}
	if len(exposures) != 0 {
		t.Fatalf("refused evaluation reserved %d held-out exposures", len(exposures))
	}
	evaluations, e := m.config.Store.List("harness_evaluation")
	if e != nil {
		t.Fatal(e)
	}
	if len(evaluations) != 0 {
		t.Fatalf("refused evaluation recorded %d evaluations", len(evaluations))
	}
	v, e := m.StartEvaluation(x.ID)
	if e != nil {
		t.Fatalf("refused admission consumed the candidate's only evaluation: %v", e)
	}
	_ = m.Cancel(v.ID)
	waitIdle(t, m)
}

func TestStartEvaluationAfterCloseKeepsHeldoutUnexposed(t *testing.T) {
	m, s, _ := testManager(t)
	x := completedExperimentForEvaluation(t, m, s)
	if e := m.Close(); e != nil {
		t.Fatal(e)
	}
	if _, e := m.StartEvaluation(x.ID); e == nil {
		t.Fatal("evaluation was admitted by a closed harness service")
	}
	exposures, e := m.config.Store.List("harness_exposure")
	if e != nil {
		t.Fatal(e)
	}
	if len(exposures) != 0 {
		t.Fatalf("closed service reserved %d held-out exposures", len(exposures))
	}
	evaluations, e := m.config.Store.List("harness_evaluation")
	if e != nil {
		t.Fatal(e)
	}
	if len(evaluations) != 0 {
		t.Fatalf("closed service recorded %d evaluations", len(evaluations))
	}
}
