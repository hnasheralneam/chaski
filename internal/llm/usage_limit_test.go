package llm

import "testing"

func TestExplainUsageLimit(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":{"message":"Daily limit used.","code":"usage_limit"}}`: "usage_limit",
		`{"error":{"message":"Bad key.","code":403}}`:                    "auth",
		`{"error":"no"}`: "auth",
	} {
		code, msg := Explain(newAPIError(403, body))
		if code != want || (want == "usage_limit" && msg != "Daily limit used.") {
			t.Errorf("%s: got %s, %q", body, code, msg)
		}
	}
}
