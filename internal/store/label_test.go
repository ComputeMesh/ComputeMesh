package store

import "testing"

func TestCompanyLabel(t *testing.T) {
	for name, want := range map[string]string{
		"example": "Example", "example-labs-gmbh": "Example Labs GmbH", "north-ai": "North AI", "ai-works": "AI Works",
		"bread-and-code-ltd": "Bread and Code Ltd", "se-example": "Se Example", "example-gmbh-kg": "Example GmbH KG", "4-you": "4 You",
		// Left alone, or they would look like another company.
		"example--labs": "example--labs", "example-": "example-", "ann@example.com": "ann@example.com", "": "",
	} {
		if got := CompanyLabel(name); got != want {
			t.Errorf("%s: %s, not %s", name, got, want)
		}
	}
}
