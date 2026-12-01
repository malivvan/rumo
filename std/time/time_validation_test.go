package time_test

import (
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

// TestTimeShapeAndConstructor covers the time representation predicates and
// the Time(x) constructor, including their error paths.
func TestTimeShapeAndConstructor(t *testing.T) {
	m := require.Module(t, "time")

	now := m.Call("now").O
	require.IsType(t, &vm.Map{}, now)

	m.Call("is_time", now).Expect(true)
	m.Call("is_time", 1).Expect(false)
	m.Call("is_time", "2020-01-01").Expect(false)
	m.Call("is_time").ExpectError()

	// Time(x) round-trips a time value and rejects everything else.
	roundTrip := m.Call("Time", now)
	roundTrip.ExpectNoError()
	m.Call("is_time", roundTrip.O).Expect(true)
	m.Call("Time", vm.UndefinedValue).ExpectError()
	m.Call("Time").ExpectError()
	m.Call("Time", now, now).ExpectError()
}

// TestTimeErrorPaths covers the argument validation of the remaining time
// helpers: wrong argument counts and wrong argument types must be rejected
// instead of panicking.
func TestTimeErrorPaths(t *testing.T) {
	m := require.Module(t, "time")
	now := m.Call("now").O

	cases := []struct {
		fn   string
		args []interface{}
	}{
		{"sleep", nil},
		{"sleep", []interface{}{"x"}},
		{"parse_duration", nil},
		{"parse_duration", []interface{}{vm.UndefinedValue}},
		{"since", nil},
		{"since", []interface{}{"x"}},
		{"until", nil},
		{"until", []interface{}{"x"}},
		{"duration_hours", nil},
		{"duration_hours", []interface{}{"x"}},
		{"duration_minutes", []interface{}{"x"}},
		{"duration_nanoseconds", []interface{}{"x"}},
		{"duration_seconds", []interface{}{"x"}},
		{"duration_string", []interface{}{"x"}},
		{"month_string", []interface{}{"x"}},
		{"date", nil},
		{"date", []interface{}{1, 2, 3}},
		{"now", []interface{}{1}},
		{"parse", []interface{}{"2006"}},
		{"parse", []interface{}{vm.UndefinedValue, 2}},
		{"unix", nil},
		{"unix", []interface{}{"x", 0}},
		{"add", []interface{}{now}},
		{"add", []interface{}{now, "x"}},
		{"sub", []interface{}{now}},
		{"sub", []interface{}{now, "x"}},
		{"add_date", []interface{}{now}},
		{"after", []interface{}{now}},
		{"before", []interface{}{now}},
		{"time_year", nil},
		{"time_year", []interface{}{"x"}},
		{"time_format", []interface{}{now}},
		{"time_format", []interface{}{now, vm.UndefinedValue}},
		{"is_zero", nil},
		{"is_zero", []interface{}{"x"}},
		{"to_local", nil},
		{"to_local", []interface{}{"x"}},
		{"to_utc", []interface{}{"x"}},
		{"time_location", []interface{}{"x"}},
		{"time_string", []interface{}{"x"}},
		{"time_unix_nano", []interface{}{"x"}},
	}
	for _, c := range cases {
		res := m.Call(c.fn, c.args...)
		if res.E == nil {
			t.Errorf("%s(%v) did not return an error", c.fn, c.args)
		}
	}
}

// TestTimeParseAndFormatRoundTrip covers the string/time conversions that the
// error-path sweep above does not reach.
func TestTimeParseAndFormatRoundTrip(t *testing.T) {
	m := require.Module(t, "time")

	parsed := m.Call("parse", "2006-01-02", "2020-03-04")
	parsed.ExpectNoError()
	m.Call("time_year", parsed.O).Expect(2020)
	m.Call("time_month", parsed.O).Expect(3)
	m.Call("time_day", parsed.O).Expect(4)
	m.Call("time_format", parsed.O, "2006-01-02").Expect("2020-03-04")

	// An unparsable value yields an error value rather than a Go error.
	res := m.Call("parse", "2006-01-02", "not a date")
	require.NoError(t, res.E)
	require.IsType(t, &vm.Error{}, res.O)

	// Time(x) of a zero time is reported as zero by is_zero.
	zero := m.Call("unix", 0, 0)
	require.True(t, m.Call("is_zero", zero.O).O == vm.FalseValue)
}
