package timeutil

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// RFC3339ToTime converts RFC3339 (standard extended go) to time
func RFC3339ToTime(s interface{}) (time.Time, error) {
	return time.Parse(time.RFC3339, fmt.Sprint(s))
}

// MsToTime converts a millisecond unix timestamp to go time.Time. It accepts
// any integer or float type, json.Number and numeric strings. Values it cannot
// convert return the zero time.
func MsToTime(i64 interface{}) time.Time {
	ms, ok := toInt64(i64)
	if !ok {
		return time.Time{}
	}
	// 1ms = 1000000ns
	return time.Unix(ms/1000, (ms%1000)*int64(time.Millisecond))
}

// SToTime converts a second unix timestamp to go time.Time. It accepts any
// integer or float type, json.Number and numeric strings. Values it cannot
// convert return the current time.
func SToTime(i64 interface{}) time.Time {
	s, ok := toInt64(i64)
	if !ok {
		return time.Now()
	}
	return time.Unix(s, 0)
}

// toInt64 converts the numeric types a decoded JSON document or a script
// runtime produces into an int64.
func toInt64(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		if n > math.MaxInt64 {
			return 0, false
		}
		return int64(n), true
	case float32:
		return floatToInt64(float64(n))
	case float64:
		return floatToInt64(n)
	case json.Number:
		return toInt64(n.String())
	case string:
		if i, err := strconv.ParseInt(n, 0, 64); err == nil {
			return i, true
		}
		if _, err := strconv.ParseUint(n, 0, 64); err == nil {
			// a valid unsigned integer that ParseInt refused is above math.MaxInt64
			return 0, false
		}
		if f, err := strconv.ParseFloat(n, 64); err == nil {
			return floatToInt64(f)
		}
	}
	return 0, false
}

func floatToInt64(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f >= math.MaxInt64 || f <= math.MinInt64 {
		return 0, false
	}
	return int64(f), true
}

func ParseUnixTimestamp(s string) (time.Time, error) {
	i, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.Unix(i, 0), nil
}

// ParseDuration is similar to time.ParseDuration but also supports a days unit
// ("2d", "1.5d", "1d12h"). If the unit is omitted, it defaults to seconds.
func ParseDuration(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	// default to sec
	if bareNumber.MatchString(s) {
		s += "s"
	}
	s, err := expandDays(s)
	if err != nil {
		return 0, err
	}
	return time.ParseDuration(s)
}

// bareNumber matches a number with no unit, in the forms time.ParseDuration
// accepts: "5", "-5", "1.5", "5." and ".5".
var bareNumber = regexp.MustCompile(`^[-+]?([0-9]+\.?[0-9]*|\.[0-9]+)$`)

// dayUnit matches a whole number followed by the days unit, when the unit is
// not part of a longer word.
var dayUnit = regexp.MustCompile(`(^|[^0-9.])([0-9]+\.?[0-9]*|\.[0-9]+)d($|[0-9.])`)

// expandDays rewrites every "<n>d" unit as nanoseconds, which
// time.ParseDuration understands: "1d12h" becomes "86400000000000ns12h".
// The days are parsed as hours by time.ParseDuration so fractions stay exact.
func expandDays(s string) (string, error) {
	for {
		loc := dayUnit.FindStringSubmatchIndex(s)
		if loc == nil {
			return s, nil
		}
		perDay, err := time.ParseDuration(s[loc[4]:loc[5]] + "h")
		if err != nil {
			return s, err
		}
		if perDay > math.MaxInt64/24 {
			return s, fmt.Errorf("time: invalid duration %q", s)
		}
		ns := strconv.FormatInt(int64(perDay*24), 10) + "ns"
		s = s[:loc[4]] + ns + s[loc[5]+1:]
	}
}
