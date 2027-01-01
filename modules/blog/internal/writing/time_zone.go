package writing

import (
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // Resolve time zones on hosts without a zoneinfo database.
)

const LocalTimeLayout = "2006-01-02 15:04"

var ErrRepeatedTime = errors.New("This time occurs twice when clocks change.")

func LoadTimeZone(name string) (*time.Location, error) {
	if name == "" || name == "Local" || len(name) > 80 {
		return nil, fmt.Errorf("invalid time zone %q", name)
	}
	return time.LoadLocation(name)
}

func ParseLocalTime(value string, zone *time.Location) (time.Time, error) {
	at, err := time.ParseInLocation(LocalTimeLayout, value, zone)
	if err != nil || at.Format(LocalTimeLayout) != value {
		return time.Time{}, Error("Choose a valid local time. Some times are skipped when clocks change.")
	}
	if RepeatedLocalTime(at) {
		return time.Time{}, ErrRepeatedTime
	}
	return at, nil
}

// The other offset from either adjacent interval can map the same clock time
// to another instant when the clock moves backward.
func RepeatedLocalTime(at time.Time) bool {
	since, until := at.ZoneBounds()
	_, offset := at.Zone()
	value := at.Format(LocalTimeLayout)
	for _, adjacent := range []time.Time{since.Add(-time.Second), until} {
		_, otherOffset := adjacent.Zone()
		if otherOffset != offset && at.Add(time.Duration(offset-otherOffset)*time.Second).Format(LocalTimeLayout) == value {
			return true
		}
	}
	return false
}
