// Package locale holds the small amount of language data Invoice Studio needs
// outside the web app: month names for recurring-invoice placeholders such as
// {month}, and the date style they are printed in. It never affects amounts.
//
// Adding a language: add its code to names below with twelve month names in the
// language's own spelling and capitalisation as used mid-sentence.
package locale

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Default is used when a profile has no locale or an unknown one.
const Default = "en"

type language struct {
	name   string     // the language's name in itself
	months [12]string // January … December
	// dayFirst: "1 March 2027" (true) or "March 1, 2027" (false).
	dayFirst bool
	// dayDot prints "1. März 2027" (German, Nordic languages).
	dayDot bool
	// joiner: some languages put "de" between day, month and year.
	joiner string
}

var languages = map[string]language{
	"en":    {name: "English", months: [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}, dayFirst: true},
	"en-US": {name: "English (US)", months: [12]string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"}},
	"de":    {name: "Deutsch", months: [12]string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}, dayFirst: true, dayDot: true},
	"fr":    {name: "Français", months: [12]string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre", "octobre", "novembre", "décembre"}, dayFirst: true},
	"es":    {name: "Español", months: [12]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre", "octubre", "noviembre", "diciembre"}, dayFirst: true, joiner: " de "},
	"it":    {name: "Italiano", months: [12]string{"gennaio", "febbraio", "marzo", "aprile", "maggio", "giugno", "luglio", "agosto", "settembre", "ottobre", "novembre", "dicembre"}, dayFirst: true},
	"pt":    {name: "Português", months: [12]string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}, dayFirst: true, joiner: " de "},
	"nl":    {name: "Nederlands", months: [12]string{"januari", "februari", "maart", "april", "mei", "juni", "juli", "augustus", "september", "oktober", "november", "december"}, dayFirst: true},
	"sv":    {name: "Svenska", months: [12]string{"januari", "februari", "mars", "april", "maj", "juni", "juli", "augusti", "september", "oktober", "november", "december"}, dayFirst: true},
	"da":    {name: "Dansk", months: [12]string{"januar", "februar", "marts", "april", "maj", "juni", "juli", "august", "september", "oktober", "november", "december"}, dayFirst: true, dayDot: true},
	"nb":    {name: "Norsk bokmål", months: [12]string{"januar", "februar", "mars", "april", "mai", "juni", "juli", "august", "september", "oktober", "november", "desember"}, dayFirst: true, dayDot: true},
	"fi":    {name: "Suomi", months: [12]string{"tammikuu", "helmikuu", "maaliskuu", "huhtikuu", "toukokuu", "kesäkuu", "heinäkuu", "elokuu", "syyskuu", "lokakuu", "marraskuu", "joulukuu"}, dayFirst: true, dayDot: true},
	"pl":    {name: "Polski", months: [12]string{"styczeń", "luty", "marzec", "kwiecień", "maj", "czerwiec", "lipiec", "sierpień", "wrzesień", "październik", "listopad", "grudzień"}, dayFirst: true},
	"cs":    {name: "Čeština", months: [12]string{"leden", "únor", "březen", "duben", "květen", "červen", "červenec", "srpen", "září", "říjen", "listopad", "prosinec"}, dayFirst: true, dayDot: true},
	"tr":    {name: "Türkçe", months: [12]string{"Ocak", "Şubat", "Mart", "Nisan", "Mayıs", "Haziran", "Temmuz", "Ağustos", "Eylül", "Ekim", "Kasım", "Aralık"}, dayFirst: true},
	"id":    {name: "Bahasa Indonesia", months: [12]string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}, dayFirst: true},
	"ms":    {name: "Bahasa Melayu", months: [12]string{"Januari", "Februari", "Mac", "April", "Mei", "Jun", "Julai", "Ogos", "September", "Oktober", "November", "Disember"}, dayFirst: true},
	"ro":    {name: "Română", months: [12]string{"ianuarie", "februarie", "martie", "aprilie", "mai", "iunie", "iulie", "august", "septembrie", "octombrie", "noiembrie", "decembrie"}, dayFirst: true},
}

// Locale is one supported language, for pickers.
type Locale struct {
	Code string `json:"code" example:"en"`
	Name string `json:"name" example:"English"`
}

// List returns the supported locales, English first, then by code.
func List() []Locale {
	out := make([]Locale, 0, len(languages))
	for code, l := range languages {
		out = append(out, Locale{Code: code, Name: l.name})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Code, out[j].Code
		if (a == Default) != (b == Default) {
			return a == Default
		}
		return a < b
	})
	return out
}

// Valid reports whether code is a supported locale.
func Valid(code string) bool {
	_, ok := languages[code]
	return ok
}

// Normalize returns code if it is supported, otherwise Default.
func Normalize(code string) string {
	code = strings.TrimSpace(code)
	if Valid(code) {
		return code
	}
	return Default
}

func lookup(code string) language {
	if l, ok := languages[code]; ok {
		return l
	}
	return languages[Default]
}

// Month returns the name of t's month in the locale.
func Month(code string, t time.Time) string { return lookup(code).months[t.Month()-1] }

// Date prints a date with the month spelled out in the locale, e.g.
// "1 March 2027" (en), "March 1, 2027" (en-US), "1. März 2027" (de),
// "1 de marzo de 2027" (es).
func Date(code string, t time.Time) string {
	l := lookup(code)
	m := l.months[t.Month()-1]
	switch {
	case !l.dayFirst:
		return fmt.Sprintf("%s %d, %d", m, t.Day(), t.Year())
	case l.dayDot:
		return fmt.Sprintf("%d. %s %d", t.Day(), m, t.Year())
	case l.joiner != "":
		return fmt.Sprintf("%d%s%s%s%d", t.Day(), l.joiner, m, l.joiner, t.Year())
	default:
		return fmt.Sprintf("%d %s %d", t.Day(), m, t.Year())
	}
}
