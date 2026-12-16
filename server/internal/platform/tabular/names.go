package tabular

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const (
	maxSheetName = 31
	maxFileStem  = 40
)

// FileStem folds s into a file name's stem a browser keeps as it is: lower-case
// ASCII letters and digits with single hyphens between words, at most 40
// bytes. Vietnamese letters lose their marks ("Lớp Đông" is "lop-dong"). It is
// empty when nothing is left.
func FileStem(s string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		switch {
		case r == 'đ':
			r = 'd'
		case unicode.Is(unicode.Mn, r):
			continue
		}
		if r < utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			if hyphen && b.Len() > 0 {
				b.WriteByte('-')
			}
			hyphen = false
			b.WriteRune(r)
			if b.Len() >= maxFileStem {
				break
			}
			continue
		}
		hyphen = true
	}
	return strings.Trim(b.String()[:min(b.Len(), maxFileStem)], "-")
}

// SheetNames hands out the names of a workbook's sheets: each without the
// characters Excel refuses ([]:*?/\), without a leading or trailing
// apostrophe, at most 31 characters, and unique regardless of case, a second
// "Lớp A" becoming "Lớp A (2)". An empty name becomes "Sheet".
type SheetNames struct {
	taken map[string]bool
}

// Name returns the sheet name for s and takes it.
func (n *SheetNames) Name(s string) string {
	if n.taken == nil {
		n.taken = map[string]bool{}
	}
	base := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) || unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	base = strings.TrimSpace(strings.Trim(strings.TrimSpace(base), "'"))
	if base == "" {
		base = "Sheet"
	}
	name := cut(base, maxSheetName)
	for i := 2; n.taken[strings.ToLower(name)]; i++ {
		suffix := " (" + strconv.Itoa(i) + ")"
		name = strings.TrimSpace(cut(base, maxSheetName-utf8.RuneCountInString(suffix))) + suffix
	}
	n.taken[strings.ToLower(name)] = true
	return name
}

func cut(s string, runes int) string {
	if utf8.RuneCountInString(s) <= runes {
		return s
	}
	return string([]rune(s)[:runes])
}
