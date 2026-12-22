package database

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// Numbers, text and days the way the desktop's JavaScript has them. A result
// is stored in data.csv, so one digit or one letter case off would have the
// two programs rewriting each other's cells.

func isFinite(n float64) bool { return !math.IsNaN(n) && !math.IsInf(n, 0) }

// jsNumber reads digits already known to be a number; one too large is an
// infinity, as in JavaScript.
func jsNumber(digits string) float64 {
	n, _ := strconv.ParseFloat(digits, 64)
	return n
}

var (
	storedNumberRe = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?$`)
	plainNumberRe  = regexp.MustCompile(`^-?(0|[1-9]\d{0,14})(\.\d+)?$`)
)

// cellNumber is the number a trimmed cell holds.
func cellNumber(cell string) (float64, bool) {
	if !storedNumberRe.MatchString(cell) {
		return 0, false
	}
	n := jsNumber(cell)
	return n, isFinite(n)
}

// plainNumber is a trimmed text that is plainly a number. A code such as
// `007`, and a number too long to hold exactly, stay text.
func plainNumber(cell string) (float64, bool) {
	if !plainNumberRe.MatchString(cell) {
		return 0, false
	}
	return jsNumber(cell), true
}

// fifteenDigits rounds to 15 significant digits, a half away from zero as
// JavaScript's toPrecision does. strconv sends a half to the even digit.
func fifteenDigits(n float64) float64 {
	if !isFinite(n) || n == 0 {
		return n
	}
	digits := strconv.FormatFloat(n, 'e', 14, 64)
	// Only a number of exactly 16 digits ending in 5 can sit on the half.
	if shortest := strconv.FormatFloat(math.Abs(n), 'e', -1, 64); len(shortest) > 17 && shortest[17] == 'e' && shortest[16] == '5' {
		exact, _ := new(big.Rat).SetString(shortest)
		if exact != nil && exact.Cmp(new(big.Rat).SetFloat64(math.Abs(n))) == 0 {
			digits = strconv.FormatFloat(math.Nextafter(n, math.Copysign(math.Inf(1), n)), 'e', 14, 64)
		}
	}
	return jsNumber(digits)
}

// numberText is a calculated number as a cell stores it, without the tail
// binary fractions leave (0.1 + 0.2 is 0.3).
func numberText(n float64) string {
	n = fifteenDigits(n)
	switch size := math.Abs(n); {
	case math.IsNaN(n):
		return "NaN"
	case math.IsInf(n, 1):
		return "Infinity"
	case math.IsInf(n, -1):
		return "-Infinity"
	case n == 0:
		return "0"
	case size < 1e21 && size >= 1e-6:
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	s := strconv.FormatFloat(n, 'e', -1, 64)
	// JavaScript writes 1e-7 where strconv writes 1e-07.
	if at := len(s) - 2; s[at] == '0' && (s[at-1] == '-' || s[at-1] == '+') {
		s = s[:at] + s[at+1:]
	}
	return s
}

// --- text ---

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// jsLower and jsUpper map whole strings and not letters one by one: ß is SS in
// capitals, and a capital sigma ends a word as ς.
func jsLower(s string) string {
	if isASCII(s) {
		return strings.ToLower(s)
	}
	return cases.Lower(language.Und).String(s)
}

func jsUpper(s string) string {
	if isASCII(s) {
		return strings.ToUpper(s)
	}
	return cases.Upper(language.Und).String(s)
}

func utf16Units(s string) []uint16 { return utf16.Encode([]rune(s)) }

func utf16Length(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// compareUTF16 orders two texts by their UTF-16 units, which puts an emoji
// before U+E000 to U+FFFF where UTF-8 order puts it after.
func compareUTF16(a, b string) int {
	if isASCII(a) || isASCII(b) {
		return strings.Compare(a, b)
	}
	x, y := []rune(a), []rune(b)
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] == y[i] {
			continue
		}
		if (x[i] > 0xffff) != (y[i] > 0xffff) {
			l, r := utf16Units(string(x[i])), utf16Units(string(y[i]))
			return int(l[0]) - int(r[0])
		}
		return int(x[i]) - int(y[i])
	}
	return len(x) - len(y)
}

// --- days ---

// The days a cell can store, 0000-01-01 to 9999-12-31, and the last day either
// way that JavaScript has a date for.
const (
	firstStoredDay = -719528
	lastStoredDay  = 2932896
	lastDateDay    = 100_000_000
)

// dayNumber counts the days from 1970-01-01 to a date of the Gregorian
// calendar, taken back before its time. Month is 1 to 12; date may be any.
func dayNumber(year, month, date int64) int64 {
	if month <= 2 {
		year--
		month += 12
	}
	era := floorDiv(year, 400)
	inEra := year - era*400
	ofYear := (153*(month-3)+2)/5 + date - 1
	return era*146097 + inEra*365 + inEra/4 - inEra/100 + ofYear - 719468
}

// civilDate is the date dayNumber counts to day.
func civilDate(day int64) (year, month, date int64) {
	day += 719468
	era := floorDiv(day, 146097)
	inEra := day - era*146097
	years := (inEra - inEra/1460 + inEra/36524 - inEra/146096) / 365
	ofYear := inEra - (365*years + years/4 - years/100)
	shifted := (5*ofYear + 2) / 153
	date = ofYear - (153*shifted+2)/5 + 1
	year, month = years+era*400, shifted+3
	if month > 12 {
		month -= 12
		year++
	}
	return year, month, date
}

func floorDiv(a, b int64) int64 {
	q := a / b
	if a%b < 0 {
		q--
	}
	return q
}

func dayFromISO(s string) (float64, bool) {
	if !isoDateRe.MatchString(s) {
		return 0, false
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return 0, false
	}
	return float64(dayNumber(int64(t.Year()), int64(t.Month()), int64(t.Day()))), true
}

// isoFromDay is a day as a cell stores it, or "": a cell has four-digit years
// only, so nothing outside them is a date.
func isoFromDay(n float64) string {
	n = math.Floor(n)
	if !(n >= firstStoredDay && n <= lastStoredDay) {
		return ""
	}
	year, month, date := civilDate(int64(n))
	pad := func(n int64, width int) string {
		s := strconv.FormatInt(n, 10)
		return strings.Repeat("0", width-len(s)) + s
	}
	return pad(year, 4) + "-" + pad(month, 2) + "-" + pad(date, 2)
}

// wholeDay is the day a number falls on, when there is a date for it.
func wholeDay(n float64) (int64, bool) {
	n = math.Floor(n)
	if !(math.Abs(n) <= lastDateDay) {
		return 0, false
	}
	return int64(n), true
}

// makeDay is the day of a year, a month and a date that may each run over, as
// JavaScript's Date takes them. The arguments are whole or not finite.
func makeDay(year, month, date float64) (int64, bool) {
	if !(math.Abs(year) <= 1e6 && math.Abs(month) <= 1e7 && math.Abs(date) <= 1e9) {
		return 0, false
	}
	months := int64(year)*12 + int64(month) - 1
	first := dayNumber(floorDiv(months, 12), months-floorDiv(months, 12)*12+1, 1)
	return wholeDay(float64(first) + date - 1)
}

func dayFromParts(year, month, date float64) scalar {
	day, ok := makeDay(year, month, date)
	if !ok || isoFromDay(float64(day)) == "" {
		return failure(errNum)
	}
	return dayValue(float64(day))
}

// --- powers ---

// jsPow is x to the power y. math.Pow multiplies its way there and is off in
// the 15th digit for one result in five, which shows in a cell. This is
// FreeBSD's /usr/src/lib/msun/src/e_pow.c, whose notice follows. JavaScript
// leaves the last bit of a power to each engine, so one result in some hundreds
// still differs from a given browser's in its 15th digit.
//
// ====================================================
// Copyright (C) 2004 by Sun Microsystems, Inc. All rights reserved.
//
// Permission to use, copy, modify, and distribute this
// software is freely granted, provided that this notice
// is preserved.
// ====================================================
//
// Products are converted before they are added so no processor fuses the two
// steps, which would round differently on arm64 and amd64.
func jsPow(x, y float64) float64 {
	const (
		two53  = 1 << 53
		l1     = 5.99999999999994648725e-01
		l2     = 4.28571428578550184252e-01
		l3     = 3.33333329818377432918e-01
		l4     = 2.72728123808534006489e-01
		l5     = 2.30660745775561754067e-01
		l6     = 2.06975017800338417784e-01
		p1     = 1.66666666666666019037e-01
		p2     = -2.77777777770155933842e-03
		p3     = 6.61375632143793436117e-05
		p4     = -1.65339022054652515390e-06
		p5     = 4.13813679705723846039e-08
		lg2    = 6.93147180559945286227e-01
		lg2h   = 6.93147182464599609375e-01
		lg2l   = -1.90465429995776804525e-09
		cp     = 9.61796693925975554329e-01
		cpH    = 9.61796700954437255859e-01
		cpL    = -7.02846165095275826516e-09
		dpHigh = 5.84962487220764160156e-01
		dpLow  = 1.35003920212974897128e-08
	)
	switch {
	case y == 0:
		return 1
	case math.IsNaN(x) || math.IsNaN(y) || (math.IsInf(y, 0) && math.Abs(x) == 1):
		return math.NaN()
	case y == 1:
		return x
	case y == 2:
		return x * x
	case x == 0 || math.IsInf(x, 0) || math.IsInf(y, 0):
		return math.Pow(x, y)
	}
	sign := 1.0
	if x < 0 {
		if y != math.Trunc(y) {
			return math.NaN()
		}
		if math.Mod(y, 2) != 0 {
			sign = -1
		}
	}
	ax := math.Abs(x)
	if ax == 1 {
		return sign
	}
	if y == 0.5 {
		return math.Sqrt(x)
	}
	if y == -1 {
		return 1 / x
	}
	// Past these the result is out of range whichever way x leans from 1.
	if math.Abs(y) > 1<<64 {
		if (ax > 1) == (y > 0) {
			return math.Inf(int(sign))
		}
		return 0
	}
	high := func(v float64) float64 {
		return math.Float64frombits(math.Float64bits(v) &^ 0xffffffff)
	}
	hi := func(v float64) int32 { return int32(math.Float64bits(v) >> 32) }
	withHi := func(v float64, h int32) float64 {
		return math.Float64frombits(uint64(uint32(h))<<32 | math.Float64bits(v)&0xffffffff)
	}

	n := int32(0)
	ix := hi(ax)
	if ix < 0x00100000 {
		ax *= two53
		n -= 53
		ix = hi(ax)
	}
	n += (ix >> 20) - 0x3ff
	j := ix & 0x000fffff
	ix = j | 0x3ff00000
	k := int32(0)
	switch {
	case j <= 0x3988E:
	case j < 0xBB67A:
		k = 1
	default:
		n++
		ix -= 0x00100000
	}
	ax = withHi(ax, ix)
	bp, dpH, dpL := 1.0, 0.0, 0.0
	if k == 1 {
		bp, dpH, dpL = 1.5, dpHigh, dpLow
	}

	u := ax - bp
	v := 1 / (ax + bp)
	ss := u * v
	sH := high(ss)
	tH := math.Float64frombits(uint64(uint32(((ix>>1)|0x20000000)+0x00080000+(k<<18))) << 32)
	tL := ax - (tH - bp)
	sL := v * ((u - float64(sH*tH)) - float64(sH*tL))
	s2 := ss * ss
	r := s2 * s2 * (l1 + float64(s2*(l2+float64(s2*(l3+float64(s2*(l4+float64(s2*(l5+float64(s2*l6))))))))))
	r += float64(sL * (sH + ss))
	s2 = sH * sH
	tH = high(3.0 + s2 + r)
	tL = r - ((tH - 3.0) - s2)
	u = sH * tH
	v = float64(sL*tH) + float64(tL*ss)
	pH := high(u + v)
	pL := v - (pH - u)
	zH := cpH * pH
	zL := float64(cpL*pH) + float64(pL*cp) + dpL
	t := float64(n)
	t1 := high(((zH + zL) + dpH) + t)
	t2 := zL - (((t1 - t) - dpH) - zH)

	y1 := high(y)
	pL = float64((y-y1)*t1) + float64(y*t2)
	pH = y1 * t1
	z := pL + pH
	j, low := hi(z), uint32(math.Float64bits(z))
	const overflowTail = 8.0085662595372944372e-17
	if j >= 0x40900000 {
		if (j-0x40900000)|int32(low) != 0 || pL+overflowTail > z-pH {
			return math.Inf(int(sign))
		}
	} else if j&0x7fffffff >= 0x4090cc00 {
		if uint32(j)-0xc090cc00|low != 0 || pL <= z-pH {
			return 0
		}
	}
	i := j & 0x7fffffff
	k = (i >> 20) - 0x3ff
	n = 0
	if i > 0x3fe00000 {
		n = j + (0x00100000 >> (k + 1))
		k = ((n & 0x7fffffff) >> 20) - 0x3ff
		t = math.Float64frombits(uint64(uint32(n&^(0x000fffff>>k))) << 32)
		n = ((n & 0x000fffff) | 0x00100000) >> (20 - k)
		if j < 0 {
			n = -n
		}
		pH -= t
	}
	t = high(pL + pH)
	u = t * lg2h
	v = float64((pL-(t-pH))*lg2) + float64(t*lg2l)
	z = u + v
	w := v - (z - u)
	t = z * z
	t1 = z - float64(t*(p1+float64(t*(p2+float64(t*(p3+float64(t*(p4+float64(t*p5)))))))))
	r = float64(z*t1)/(t1-2.0) - (w + float64(z*w))
	z = 1.0 - (r - z)
	if j = hi(z) + (n << 20); j>>20 <= 0 {
		return sign * math.Ldexp(z, int(n))
	}
	return sign * withHi(z, j)
}
