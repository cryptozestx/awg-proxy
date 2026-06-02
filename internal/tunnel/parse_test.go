package tunnel

import (
	"strings"
	"testing"
)

func TestParseRulesContentReturnsPerLineErrors(t *testing.T) {
	rules, errs := ParseRulesContent(strings.Join([]string{
		"# comment",
		"exclude_ip = 10.0.0.1",
		"exclude_ip = 999.0.0.1",
		"not a rule",
		"exclude_cidr = 192.168.0.0/16",
		"exclude_domain = *.example.*",
		"exclude_domain = bad..pattern",
		"unknown_key = 1.2.3.4",
	}, "\n"))
	if len(rules) != 3 {
		t.Fatalf("len(rules) = %d, want 3", len(rules))
	}
	if len(errs) != 4 {
		t.Fatalf("len(errs) = %d, want 4; got %v", len(errs), errs)
	}
	wantErrSubstrings := []string{"999.0.0.1", "not a rule", "bad..pattern", "unknown_key"}
	for _, sub := range wantErrSubstrings {
		found := false
		for _, e := range errs {
			if strings.Contains(e, sub) {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("errors missing substring %q: %v", sub, errs)
		}
	}
}
