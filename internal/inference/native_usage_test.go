package inference

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A rejected duplicate usage event must not rewrite the counts of the receipt
// that was already accepted for this response.
func TestNativeRejectedDuplicateUsageKeepsAcceptedCounts(t *testing.T) {
	accepted := sseEvent(`{"choices":[],"usage":{"prompt_tokens":5,"completion_tokens":2}}`)
	for _, test := range []struct{ name, duplicate string }{
		{"partial duplicate", `{"prompt_tokens":900}`},
		{"complete duplicate", `{"prompt_tokens":900,"completion_tokens":1}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, nativeFinish("stop")+accepted+sseEvent(`{"choices":[],"usage":`+test.duplicate+`}`)+sseEvent("[DONE]"))
			}))
			defer server.Close()
			backend := nativeFixture(t, ProviderMLXServe, server.URL, nil)
			var receipt ChatChunk
			receipts := 0
			err := backend.Generate(t.Context(), nativeRequest(), nil, func(c ChatChunk) { receipt = c; receipts++ })
			if err == nil || err.Error() != "duplicate native usage receipt" {
				t.Fatalf("duplicate usage was not rejected: %v", err)
			}
			if receipts != 1 || !receipt.TokenCountsPresent || receipt.PromptEvalCount != 5 || receipt.EvalCount != 2 {
				t.Fatalf("rejected duplicate rewrote the accepted receipt: receipts=%d present=%v prompt=%d completion=%d", receipts, receipt.TokenCountsPresent, receipt.PromptEvalCount, receipt.EvalCount)
			}
		})
	}
}
