package clients

import (
	"strings"
	"unicode"

	"invoice-studio/api/internal/document"
)

// countryByName maps normalized English names and common aliases to ISO2 codes.
var countryByName = map[string]string{}

func init() {
	for a := 'A'; a <= 'Z'; a++ {
		for b := 'A'; b <= 'Z'; b++ {
			code := string([]rune{a, b})
			if name := document.CountryName(code); name != "" {
				countryByName[normCountry(name)] = code
			}
		}
	}
	for alias, code := range map[string]string{
		"usa": "US", "us": "US", "u.s.": "US", "u.s.a.": "US", "united states of america": "US", "america": "US",
		"uk": "GB", "u.k.": "GB", "great britain": "GB", "britain": "GB", "england": "GB", "scotland": "GB",
		"wales": "GB", "northern ireland": "GB",
		"uae": "AE", "u.a.e.": "AE", "emirates": "AE",
		"turkey": "TR", "czech republic": "CZ", "holland": "NL", "the netherlands": "NL",
		"korea": "KR", "republic of korea": "KR", "korea, republic of": "KR",
		"ksa": "SA", "viet nam": "VN", "deutschland": "DE", "espana": "ES", "españa": "ES",
		"schweiz": "CH", "suisse": "CH", "österreich": "AT", "osterreich": "AT", "italia": "IT",
		"brasil": "BR", "méxico": "MX", "polska": "PL", "sverige": "SE", "norge": "NO", "danmark": "DK",
		"suomi": "FI", "nederland": "NL", "belgique": "BE", "belgië": "BE", "éire": "IE",
	} {
		countryByName[normCountry(alias)] = code
	}
}

func normCountry(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || r == '-' || r == '_'
	}), " ")
}

// ParseCountry turns a country code or English name into an ISO2 code. It
// returns false when the value is not empty and can't be matched unambiguously.
func ParseCountry(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if len(s) == 2 && document.ValidCountry(s) {
		return strings.ToUpper(s), true
	}
	code, ok := countryByName[normCountry(s)]
	return code, ok
}
