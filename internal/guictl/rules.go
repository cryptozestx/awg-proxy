package guictl

import (
	"bufio"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"

	dnsruntime "awg-proxy/internal/dns"
)

// Rule is the user-facing representation of a bypass rule.
type Rule struct {
	ID    string `json:"id"`
	Type  string `json:"type"`
	Value string `json:"value"`
}

// ruleType is the on-disk keyword from tunnel.rules.
func (r Rule) ruleType() string {
	switch r.Type {
	case "domain":
		return "exclude_domain"
	case "ip":
		return "exclude_ip"
	case "cidr":
		return "exclude_cidr"
	}
	return ""
}

func (r Rule) serialise() string {
	return fmt.Sprintf("%s = %s", r.ruleType(), r.Value)
}

func (r Rule) validate() error {
	switch r.Type {
	case "ip":
		addr, err := netip.ParseAddr(r.Value)
		if err != nil {
			return fmt.Errorf("invalid ip %q: %w", r.Value, err)
		}
		if !addr.Is4() {
			return fmt.Errorf("ip %q must be IPv4", r.Value)
		}
	case "cidr":
		prefix, err := netip.ParsePrefix(r.Value)
		if err != nil {
			return fmt.Errorf("invalid cidr %q: %w", r.Value, err)
		}
		if !prefix.Addr().Is4() {
			return fmt.Errorf("cidr %q must be IPv4", r.Value)
		}
	case "domain":
		if err := dnsruntime.ValidateDomainPattern(r.Value); err != nil {
			return fmt.Errorf("invalid domain %q: %w", r.Value, err)
		}
	default:
		return fmt.Errorf("unknown rule type %q", r.Type)
	}
	return nil
}

func ruleID(t, v string) string {
	return t + ":" + strings.ToLower(v)
}

// RulesStore owns a rules.conf file. All writes go through this type so the
// file remains byte-compatible with tunnel.LoadRules.
type RulesStore struct {
	path string
}

func NewRulesStore(path string) *RulesStore {
	return &RulesStore{path: path}
}

func (s *RulesStore) load() ([]Rule, error) {
	file, err := os.Open(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("open rules: %w", err)
	}
	defer file.Close()

	var rules []Rule
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if idx := strings.IndexAny(line, "#;"); idx >= 0 {
			line = line[:idx]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("parse rule line %q", line)
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		var t string
		switch key {
		case "exclude_ip":
			t = "ip"
		case "exclude_cidr":
			t = "cidr"
		case "exclude_domain":
			t = "domain"
		default:
			return nil, fmt.Errorf("unknown rule key %q", key)
		}
		rules = append(rules, Rule{ID: ruleID(t, value), Type: t, Value: value})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read rules: %w", err)
	}
	return rules, nil
}

func (s *RulesStore) write(rules []Rule) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("create rules dir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".rules-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp rules: %w", err)
	}
	tmpPath := tmp.Name()
	writer := bufio.NewWriter(tmp)
	for _, r := range rules {
		if _, err := fmt.Fprintln(writer, r.serialise()); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
			return fmt.Errorf("write rules: %w", err)
		}
	}
	if err := writer.Flush(); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("flush rules: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("chmod rules: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close rules: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename rules: %w", err)
	}
	return nil
}

// List returns the rules in their on-disk order.
func (s *RulesStore) List() ([]Rule, error) {
	return s.load()
}

// Add appends a rule. Validation runs first; duplicate rules (same type+value)
// are silently ignored.
func (s *RulesStore) Add(r Rule) error {
	if err := r.validate(); err != nil {
		return err
	}
	r.ID = ruleID(r.Type, r.Value)
	rules, err := s.load()
	if err != nil {
		return err
	}
	for _, existing := range rules {
		if existing.ID == r.ID {
			return nil
		}
	}
	rules = append(rules, r)
	return s.write(rules)
}

// Remove deletes the rule whose ID matches. A missing rule is not an error.
func (s *RulesStore) Remove(id string) error {
	rules, err := s.load()
	if err != nil {
		return err
	}
	out := rules[:0]
	found := false
	for _, r := range rules {
		if r.ID == id && !found {
			found = true
			continue
		}
		out = append(out, r)
	}
	if !found {
		return nil
	}
	return s.write(out)
}
