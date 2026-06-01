package dns

import "testing"

func TestDomainRuleMatchesDelimobilWildcard(t *testing.T) {
	rule := DomainRule{Pattern: "*.delimobil.*"}

	matches := []string{
		"git.delimobil.ru",
		"guido.st.delimobil.ru",
		"ride-frontend-mobile.st.delimobil.ru",
		"GIT.DELIMOBIL.RU.",
	}
	for _, host := range matches {
		if !rule.Matches(host) {
			t.Fatalf("Matches(%q) = false, want true", host)
		}
	}

	nonMatches := []string{
		"ya.ru",
		"openai.com",
		"delimobil.ru",
		"git.delimobil",
		"git.delimobil.ru.evil.com",
		"x.delimobil.attacker.com",
		".delimobil.ru",
		"git.delimobil.ru..",
	}
	for _, host := range nonMatches {
		if rule.Matches(host) {
			t.Fatalf("Matches(%q) = true, want false", host)
		}
	}
}

func TestValidateDomainPatternRejectsCommaSeparatedList(t *testing.T) {
	err := ValidateDomainPattern("*.delimobil.*, *guido.st.delimobil.*")
	if err == nil {
		t.Fatal("ValidateDomainPattern succeeded, want error")
	}
}

func TestValidateDomainPatternRejectsEmbeddedWildcard(t *testing.T) {
	err := ValidateDomainPattern("*guido.st.delimobil.*")
	if err == nil {
		t.Fatal("ValidateDomainPattern succeeded, want error")
	}
}

func TestValidateDomainPatternRejectsURLPath(t *testing.T) {
	err := ValidateDomainPattern("guido.st.delimobil.ru/users")
	if err == nil {
		t.Fatal("ValidateDomainPattern succeeded, want error")
	}
}

func TestValidateDomainPatternRejectsSchemeURL(t *testing.T) {
	err := ValidateDomainPattern("https://guido.st.delimobil.ru")
	if err == nil {
		t.Fatal("ValidateDomainPattern succeeded, want error")
	}
}

func TestValidateDomainPatternAllowsWholeLabelWildcard(t *testing.T) {
	if err := ValidateDomainPattern("*.guido.st.delimobil.*"); err != nil {
		t.Fatalf("ValidateDomainPattern returned error: %v", err)
	}
}
