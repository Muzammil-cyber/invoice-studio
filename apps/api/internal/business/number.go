package business

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// DefaultNumberFormat is used when a profile has no format of its own.
const DefaultNumberFormat = "{prefix}-{year}-{seq:3}"

// DefaultEstimatePrefix is the estimate prefix of a profile that never set one.
const DefaultEstimatePrefix = "EST"

var numberToken = regexp.MustCompile(`\{[^{}]*\}`)

// ValidateNumberFormat checks an invoice number format. It must contain {seq}
// or {seq:N} (N from 1 to 9) exactly once and may also use {prefix} and {year}.
// Any other text is printed as is; braces may only appear in tokens.
func ValidateNumberFormat(format string) error {
	if strings.TrimSpace(format) == "" {
		return errors.New("enter a number format, for example {prefix}-{year}-{seq:3}")
	}
	seqs := 0
	for _, tok := range numberToken.FindAllString(format, -1) {
		switch name := tok[1 : len(tok)-1]; {
		case name == "prefix" || name == "year":
		case name == "seq":
			seqs++
		case strings.HasPrefix(name, "seq:"):
			n, err := strconv.Atoi(name[4:])
			if err != nil || n < 1 || n > 9 || name[4:] != strconv.Itoa(n) {
				return fmt.Errorf("%s is not valid: use {seq} or {seq:N} with N from 1 to 9", tok)
			}
			seqs++
		default:
			return fmt.Errorf("%s is not a known token: use {prefix}, {year}, {seq} or {seq:N}", tok)
		}
	}
	if seqs == 0 {
		return errors.New("the format must contain {seq} or {seq:N} so every invoice gets its own number")
	}
	if seqs > 1 {
		return errors.New("use {seq} only once")
	}
	if rest := numberToken.ReplaceAllString(format, ""); strings.ContainsAny(rest, "{}") {
		return errors.New("braces can only be used around {prefix}, {year} and {seq}")
	}
	return nil
}

// FormatNumber builds an invoice number from a format (see
// ValidateNumberFormat). {seq:N} pads the sequence with zeros to at least N
// digits; longer numbers are never cut. Unknown tokens are left as they are.
//
//	FormatNumber("{prefix}-{year}-{seq:3}", "INV", 2027, 7) == "INV-2027-007"
func FormatNumber(format, prefix string, year int, seq int64) string {
	return numberToken.ReplaceAllStringFunc(format, func(tok string) string {
		switch name := tok[1 : len(tok)-1]; {
		case name == "prefix":
			return prefix
		case name == "year":
			return strconv.Itoa(year)
		case name == "seq":
			return strconv.FormatInt(seq, 10)
		case strings.HasPrefix(name, "seq:"):
			n, err := strconv.Atoi(name[4:])
			if err != nil || n < 1 || n > 9 {
				return tok
			}
			return fmt.Sprintf("%0*d", n, seq)
		}
		return tok
	})
}

// Period is the invoice_number_sequences period for a format: the year when
// the format contains {year} (numbering restarts every year), otherwise "".
func Period(format string, year int) string {
	if strings.Contains(format, "{year}") {
		return strconv.Itoa(year)
	}
	return ""
}
