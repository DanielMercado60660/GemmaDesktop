package harness

import (
	"context"
	"errors"
	"testing"
)

// The cancel request can arrive after the worker recorded its terminal state
// (or target only development grading of a finished campaign). Finished
// evidence must keep its recorded outcome.
func TestCancelDoesNotRewriteFinishedExperiment(t *testing.T) {
	for _, status := range []string{"completed", "failed"} {
		t.Run(status, func(t *testing.T) {
			m, s, _ := testManager(t)
			x, e := m.Start(s, Content{}, Author{})
			if e != nil {
				t.Fatal(e)
			}
			x.Status = status
			x.FinishedAt = "2026-01-02T03:04:05Z"
			if status == "completed" {
				x.CandidateID = x.Spec.BaseRevisionID
			} else {
				x.Error = "independent reflection rejected the candidate"
			}
			if e = m.put("experiment", x); e != nil {
				t.Fatal(e)
			}
			if e = m.Cancel(x.ID); e != nil {
				t.Fatal(e)
			}
			var after Experiment
			if e = m.get("experiment", x.ID, &after); e != nil {
				t.Fatal(e)
			}
			if after.Status != status || after.FinishedAt != x.FinishedAt {
				t.Fatalf("late cancel rewrote finished experiment: status %q finishedAt %q", after.Status, after.FinishedAt)
			}
		})
	}
}

func TestLateCancelKeepsCompletedCandidateEvaluable(t *testing.T) {
	m, s, _ := testManager(t)
	m.config.Grade = func(context.Context, Task, Trial) (Grade, error) { return Grade{}, errors.New("test stop") }
	x, e := m.Start(s, Content{}, Author{})
	if e != nil {
		t.Fatal(e)
	}
	x.Status = "completed"
	x.CandidateID = x.Spec.BaseRevisionID
	if e = m.put("experiment", x); e != nil {
		t.Fatal(e)
	}
	if e = m.Cancel(x.ID); e != nil {
		t.Fatal(e)
	}
	v, e := m.StartEvaluation(x.ID)
	if e != nil {
		t.Fatalf("late cancel destroyed the frozen candidate: %v", e)
	}
	_ = m.Cancel(v.ID)
	waitIdle(t, m)
}

func TestCancelDoesNotRewriteCompletedEvaluation(t *testing.T) {
	m, _, _ := testManager(t)
	v := Evaluation{ID: "evaluation-already-completed", ExperimentID: "experiment", Status: "completed", FinishedAt: "2026-01-02T03:04:05Z", Results: []EvalResult{}}
	if e := m.put("evaluation", v); e != nil {
		t.Fatal(e)
	}
	if e := m.Cancel(v.ID); e != nil {
		t.Fatal(e)
	}
	var after Evaluation
	if e := m.get("evaluation", v.ID, &after); e != nil {
		t.Fatal(e)
	}
	if after.Status != "completed" {
		t.Fatalf("late cancel rewrote completed evaluation to %q", after.Status)
	}
}
