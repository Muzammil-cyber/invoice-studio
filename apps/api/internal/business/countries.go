package business

import (
	"sort"
	"sync"

	"invoice-studio/api/internal/document"
)

// Country is a country addresses can be printed with.
type Country struct {
	Code string `json:"code" doc:"ISO 3166-1 alpha-2"`
	Name string `json:"name"`
}

// Countries lists every country document.ValidCountry accepts, by name.
var Countries = sync.OnceValue(func() []Country {
	var out []Country
	for a := 'A'; a <= 'Z'; a++ {
		for b := 'A'; b <= 'Z'; b++ {
			code := string([]rune{a, b})
			if name := document.CountryName(code); name != "" {
				out = append(out, Country{Code: code, Name: name})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
})
