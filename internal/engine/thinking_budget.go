package engine

import "errors"

const thinkingBudgetVersion = "thinking_budget_v1"

var ErrThinkingBudget = errors.New("experimental thinking-budget guard stopped excessive reasoning before visible output")

type thinkingBudgetMatch struct {
	Version          string `json:"version"`
	ThinkingChars    int    `json:"thinkingChars"`
	LimitChars       int    `json:"limitChars"`
	OutputTokenLimit int    `json:"outputTokenLimit"`
}

// The callback owns this exact pointer. Only its unmodified return from the
// backend proves clean interruption; a joined cleanup error is not retryable.
type thinkingBudgetStop struct{ match thinkingBudgetMatch }

func (*thinkingBudgetStop) Error() string { return ErrThinkingBudget.Error() }
func (*thinkingBudgetStop) Unwrap() error { return ErrThinkingBudget }

func thinkingBudgetLimitChars(maxOutputTokens int) int {
	if maxOutputTokens <= 0 {
		maxOutputTokens = DefaultMaxOutputTokens
	}
	limit := maxOutputTokens * 3
	if limit < 2048 {
		limit = 2048
	}
	return limit
}
