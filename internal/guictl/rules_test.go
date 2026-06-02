package guictl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRulesStoreAddAndList(t *testing.T) {
	store := NewRulesStore(filepath.Join(t.TempDir(), "rules.conf"))
	if err := store.Add(Rule{Type: "ip", Value: "10.0.0.1"}); err != nil {
		t.Fatalf("Add ip: %v", err)
	}
	if err := store.Add(Rule{Type: "cidr", Value: "192.168.0.0/16"}); err != nil {
		t.Fatalf("Add cidr: %v", err)
	}
	if err := store.Add(Rule{Type: "domain", Value: "*.example.*"}); err != nil {
		t.Fatalf("Add domain: %v", err)
	}
	rules, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rules) != 3 {
		t.Fatalf("len(rules) = %d, want 3", len(rules))
	}
	want := []string{
		"exclude_ip = 10.0.0.1",
		"exclude_cidr = 192.168.0.0/16",
		"exclude_domain = *.example.*",
	}
	for i, line := range want {
		if rules[i].serialise() != line {
			t.Fatalf("rules[%d] = %q, want %q", i, rules[i].serialise(), line)
		}
	}
}

func TestRulesStoreAddRejectsInvalidValues(t *testing.T) {
	store := NewRulesStore(filepath.Join(t.TempDir(), "rules.conf"))
	cases := []Rule{
		{Type: "ip", Value: "not-an-ip"},
		{Type: "cidr", Value: "999.0.0.0/8"},
		{Type: "domain", Value: ""},
		{Type: "ip", Value: "2001:db8::1"},
		{Type: "port", Value: "80"},
	}
	for _, r := range cases {
		if err := store.Add(r); err == nil {
			t.Fatalf("Add(%+v) succeeded, want error", r)
		}
	}
}

func TestRulesStoreAddIsIdempotent(t *testing.T) {
	store := NewRulesStore(filepath.Join(t.TempDir(), "rules.conf"))
	if err := store.Add(Rule{Type: "ip", Value: "10.0.0.1"}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := store.Add(Rule{Type: "ip", Value: "10.0.0.1"}); err != nil {
		t.Fatalf("Add duplicate: %v", err)
	}
	rules, _ := store.List()
	if len(rules) != 1 {
		t.Fatalf("len(rules) = %d, want 1", len(rules))
	}
}

func TestRulesStoreRemoveByID(t *testing.T) {
	store := NewRulesStore(filepath.Join(t.TempDir(), "rules.conf"))
	_ = store.Add(Rule{Type: "ip", Value: "10.0.0.1"})
	_ = store.Add(Rule{Type: "domain", Value: "*.example.*"})
	if err := store.Remove("domain:*.example.*"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	rules, _ := store.List()
	if len(rules) != 1 || rules[0].Value != "10.0.0.1" {
		t.Fatalf("rules = %+v", rules)
	}
}

func TestRulesStoreRemoveMissingIsNoop(t *testing.T) {
	store := NewRulesStore(filepath.Join(t.TempDir(), "rules.conf"))
	_ = store.Add(Rule{Type: "ip", Value: "10.0.0.1"})
	if err := store.Remove("domain:*.missing.*"); err != nil {
		t.Fatalf("Remove missing: %v", err)
	}
	rules, _ := store.List()
	if len(rules) != 1 {
		t.Fatalf("len(rules) = %d, want 1", len(rules))
	}
}

func TestRulesStorePersistsAcrossInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.conf")
	s1 := NewRulesStore(path)
	if err := s1.Add(Rule{Type: "ip", Value: "10.0.0.1"}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	s2 := NewRulesStore(path)
	rules, err := s2.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rules) != 1 || rules[0].Value != "10.0.0.1" {
		t.Fatalf("rules = %+v", rules)
	}
}

func TestRulesStoreImportFromFile(t *testing.T) {
	src := filepath.Join(t.TempDir(), "in.rules")
	srcContent := strings.Join([]string{
		"# imported file",
		"exclude_ip = 10.0.0.1",
		"exclude_ip = 10.0.0.1",
		"exclude_cidr = 192.168.0.0/16",
		"exclude_domain = *.example.*",
		"exclude_ip = 999.0.0.1",
		"not a rule",
	}, "\n")
	if err := os.WriteFile(src, []byte(srcContent), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	dst := NewRulesStore(filepath.Join(t.TempDir(), "rules.conf"))
	if err := dst.Add(Rule{Type: "ip", Value: "10.0.0.1"}); err != nil {
		t.Fatalf("Add: %v", err)
	}

	added, skipped, errs, err := dst.ImportFile(src)
	if err != nil {
		t.Fatalf("ImportFile returned error: %v", err)
	}
	if added != 2 {
		t.Fatalf("added = %d, want 2", added)
	}
	if skipped != 1 {
		t.Fatalf("skipped = %d, want 1", skipped)
	}
	if len(errs) != 2 {
		t.Fatalf("errors = %v, want 2 entries", errs)
	}
	rules, _ := dst.List()
	if len(rules) != 3 {
		t.Fatalf("len(rules) = %d, want 3 (1 pre-existing + 2 new)", len(rules))
	}
}

func TestRulesStoreImportFromFileMissing(t *testing.T) {
	dst := NewRulesStore(filepath.Join(t.TempDir(), "rules.conf"))
	_, _, _, err := dst.ImportFile(filepath.Join(t.TempDir(), "missing.rules"))
	if err == nil {
		t.Fatalf("ImportFile on missing file returned nil error")
	}
}
