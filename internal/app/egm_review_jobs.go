package app

import (
	"context"
	"errors"
	"time"

	"gemmadesktop.local/app/internal/store"
)

const (
	artifactReviewReceiptLimit = 32
	artifactReviewReceiptAge   = 5 * time.Minute
)

var errArtifactReviewStopped = errors.New("artifact review stopped by the user")

// c.mu protects review state and serializes Stop with artifact commits.
// Closing done publishes the outcome to waiters after releasing inference.
type artifactReviewJob struct {
	id, sessionID string
	cancel        context.CancelCauseFunc
	done          chan struct{}
	committed     bool
	finishedAt    time.Time
	result        Doc
	err           error
}

func (c *Core) startArtifactReview(requestCtx context.Context, params Doc) (Doc, error) {
	sessionID, err := required(params, "sessionId")
	if err != nil {
		return nil, err
	}
	if err := requestCtx.Err(); err != nil {
		return nil, err
	}
	// The browser's start request ends as soon as it receives the handle.
	// Only app shutdown, the review deadline, or explicit Stop end the job.
	deadline, releaseDeadline := context.WithTimeout(c.Context(), reviewTimeout)
	ctx, cancel := context.WithCancelCause(deadline)
	job := &artifactReviewJob{id: store.ID(), sessionID: sessionID, cancel: cancel, done: make(chan struct{})}
	release, err := c.reserveArtifactReviewSlot(ctx, releaseDeadline, job)
	if err != nil {
		releaseDeadline()
		return nil, err
	}
	input := clone(params)
	go func() {
		defer release()
		defer releaseDeadline()
		result, err := c.runArtifactReview(ctx, input, job)
		switch {
		case err == nil:
			result["status"] = "completed"
		case errors.Is(context.Cause(ctx), errArtifactReviewStopped) && onlyArtifactReviewCancellation(err):
			result, err = Doc{"status": "cancelled"}, nil
		}
		c.mu.Lock()
		job.result, job.err = result, err
		job.finishedAt, job.cancel = time.Now(), nil
		c.pruneArtifactReviewReceipts(job.finishedAt)
		c.mu.Unlock()
	}()
	return Doc{"reviewId": job.id}, nil
}

func (c *Core) waitArtifactReview(ctx context.Context, params Doc) (Doc, error) {
	c.mu.Lock()
	job := c.findArtifactReview(params)
	c.mu.Unlock()
	if job == nil {
		return nil, errors.New("This review is no longer available for this conversation")
	}
	select {
	case <-job.done:
		return clone(job.result), job.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (c *Core) cancelArtifactReview(params Doc) (Doc, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if job := c.findArtifactReview(params); job != nil && !job.committed && job.cancel != nil {
		job.cancel(errArtifactReviewStopped)
	}
	return Doc{}, nil
}

func (c *Core) findArtifactReview(params Doc) *artifactReviewJob {
	c.pruneArtifactReviewReceipts(time.Now())
	job := c.artifactReviews[str(params, "reviewId")]
	if job == nil || job.sessionID != str(params, "sessionId") {
		return nil
	}
	return job
}

func (c *Core) pruneArtifactReviewReceipts(now time.Time) {
	var oldestID string
	var oldest time.Time
	finished := 0
	for id, job := range c.artifactReviews {
		if job.finishedAt.IsZero() {
			continue
		}
		if now.Sub(job.finishedAt) >= artifactReviewReceiptAge {
			delete(c.artifactReviews, id)
			continue
		}
		finished++
		if oldest.IsZero() || job.finishedAt.Before(oldest) {
			oldestID, oldest = id, job.finishedAt
		}
	}
	// Only one review owns the slot. A completion can add one receipt.
	if finished > artifactReviewReceiptLimit {
		delete(c.artifactReviews, oldestID)
	}
}

// A provider may join cancellation with a runtime cleanup failure. Preserve
// that failure even when the user stopped the review.
func onlyArtifactReviewCancellation(err error) bool {
	if err == errArtifactReviewStopped || err == context.Canceled {
		return true
	}
	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		causes := joined.Unwrap()
		for _, cause := range causes {
			if !onlyArtifactReviewCancellation(cause) {
				return false
			}
		}
		return len(causes) > 0
	}
	return err != nil && onlyArtifactReviewCancellation(errors.Unwrap(err))
}
