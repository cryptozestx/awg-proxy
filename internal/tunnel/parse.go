package tunnel

import (
	"bufio"
	"fmt"
	"net/netip"
	"strings"

	dnsruntime "awg-proxy/internal/dns"
)

// ParsedRule is a single rule extracted from a tunnel rules file, with
// the line number it was found on for error reporting.
type ParsedRule struct {
	LineNo   int
	Type     string // "ip" | "cidr" | "domain"
	Value    string
	RawKey   string
	RawValue string
}

// ParseRulesContent parses tunnel rules content in the same format as
// LoadRules, but returns per-line errors instead of failing on the first
// bad line. Used by the GUI's bulk import to surface all problems at once.
func ParseRulesContent(content string) ([]ParsedRule, []string) {
	var rules []ParsedRule
	var errs []string
	scanner := bufio.NewScanner(strings.NewReader(content))
	lineNo := 0
	for scanner.Scan() {
		lineNo++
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
			errs = append(errs, fmt.Sprintf("line %d: expected key = value, got %q", lineNo, line))
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if value == "" {
			errs = append(errs, fmt.Sprintf("line %d: empty value for %s", lineNo, key))
			continue
		}
		var t string
		switch key {
		case "exclude_ip":
			t = "ip"
		case "exclude_cidr":
			t = "cidr"
		case "exclude_domain":
			t = "domain"
		default:
			errs = append(errs, fmt.Sprintf("line %d: unknown key %q", lineNo, key))
			continue
		}
		switch t {
		case "ip":
			addr, err := netip.ParseAddr(value)
			if err != nil {
				errs = append(errs, fmt.Sprintf("line %d: invalid exclude_ip %q: %v", lineNo, value, err))
				continue
			}
			if !addr.Is4() {
				errs = append(errs, fmt.Sprintf("line %d: exclude_ip must be IPv4: %s", lineNo, value))
				continue
			}
		case "cidr":
			prefix, err := netip.ParsePrefix(value)
			if err != nil {
				errs = append(errs, fmt.Sprintf("line %d: invalid exclude_cidr %q: %v", lineNo, value, err))
				continue
			}
			if !prefix.Addr().Is4() {
				errs = append(errs, fmt.Sprintf("line %d: exclude_cidr must be IPv4: %s", lineNo, value))
				continue
			}
		case "domain":
			if err := dnsruntime.ValidateDomainPattern(value); err != nil {
				errs = append(errs, fmt.Sprintf("line %d: invalid exclude_domain %q: %v", lineNo, value, err))
				continue
			}
		}
		rules = append(rules, ParsedRule{LineNo: lineNo, Type: t, Value: value, RawKey: key, RawValue: value})
	}
	if err := scanner.Err(); err != nil {
		errs = append(errs, fmt.Sprintf("read: %v", err))
	}
	return rules, errs
}
