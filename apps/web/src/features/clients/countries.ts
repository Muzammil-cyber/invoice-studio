// Countries the server accepts for client addresses (internal/document/countries.go).
// Names come from the browser in the user's language.
export const COUNTRY_CODES: readonly string[] = [
  'AE AR AT AU BD BE BG BH BR CA CH CL CN CO CY CZ DE DK EE EG ES FI FR GB GR HK HR HU ID IE IL IN IS',
  'IT JO JP KE KR KW LK LT LU LV MA MT MX MY NG NL NO NP NZ OM PE PH PK PL PT QA RO RS SA SE SG SI SK',
  'TH TR TW UA US VN ZA',
]
  .join(' ')
  .split(' ');

let names: Intl.DisplayNames | undefined;

/** The country's name in the user's language, or the code itself if unknown. */
export function countryName(code: string): string {
  if (!code) return '';
  names ??= new Intl.DisplayNames(undefined, { type: 'region' });
  try {
    return names.of(code) ?? code;
  } catch {
    return code;
  }
}

/** Options for a country select, sorted by name. */
export function countryOptions(): { value: string; label: string }[] {
  return COUNTRY_CODES.map((c) => ({ value: c, label: countryName(c) })).sort((a, b) => a.label.localeCompare(b.label));
}
