package store

import (
	"regexp"
	"strings"
)

var shortName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`)

// Words of a company name that are not simply written with a capital. The web
// page has the same list (app.js, org).
var (
	legalForms = map[string]string{"gmbh": "GmbH", "mbh": "mbH", "ag": "AG", "se": "SE", "kg": "KG", "kgaa": "KGaA", "ug": "UG", "ohg": "OHG", "gbr": "GbR",
		"ltd": "Ltd", "llc": "LLC", "plc": "PLC", "bv": "BV", "nv": "NV", "sa": "SA", "sas": "SAS", "srl": "SRL", "spa": "SpA", "ab": "AB", "oy": "Oy"}
	shortWords = map[string]string{"ai": "AI", "it": "IT", "gpu": "GPU", "hpc": "HPC", "eu": "EU", "and": "and", "of": "of"}
)

// CompanyLabel writes a company's short name the way people read it:
// "example-labs-gmbh" becomes "Example Labs GmbH", unless the company and the
// operator agreed on another name. No two companies look the same (nameFree), so
// one cannot pass for another.
func CompanyLabel(name string) string {
	if names := shown.Load(); names != nil && (*names)[name] != "" {
		return (*names)[name]
	}
	return plainLabel(name)
}

func plainLabel(name string) string {
	if !shortName.MatchString(name) || strings.Contains(name, "--") || strings.HasSuffix(name, "-") {
		return name
	}
	words := strings.Split(name, "-")
	for i, w := range words {
		if form, ok := legalForms[w]; ok && i > 0 && i >= len(words)-2 {
			words[i] = form
		} else if form, ok := shortWords[w]; ok && (i > 0 || form != w) {
			words[i] = form
		} else {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}
