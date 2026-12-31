package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/hg/gitea-telegram/internal/timeoff"
)

var holidayCountryCode = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

func loadTimeOffConfig(getenv func(string) string) (timeoff.Config, error) {
	valueOr := func(key, def string) string {
		if value := strings.TrimSpace(getenv(key)); value != "" {
			return value
		}
		return def
	}
	zone := valueOr("HOLIDAY_TIMEZONE", "Asia/Almaty")
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "Local" {
		return timeoff.Config{}, fmt.Errorf("HOLIDAY_TIMEZONE: invalid IANA timezone %q", zone)
	}

	start, err := parseWorkTime("WORK_START", valueOr("WORK_START", "08:00"))
	if err != nil {
		return timeoff.Config{}, err
	}
	end, err := parseWorkTime("WORK_END", valueOr("WORK_END", "19:00"))
	if err != nil {
		return timeoff.Config{}, err
	}
	if end <= start {
		return timeoff.Config{}, fmt.Errorf("WORK_END must be later than WORK_START on the same day")
	}
	workdays, err := parseWorkdays(valueOr("WORK_DAYS", "mon,tue,wed,thu,fri"))
	if err != nil {
		return timeoff.Config{}, err
	}

	calendarID := strings.TrimSpace(getenv("HOLIDAY_CALENDAR_ID"))
	if calendarID == "" {
		country := strings.ToLower(valueOr("HOLIDAY_COUNTRY", "kz"))
		if !holidayCountryCode.MatchString(country) {
			return timeoff.Config{}, fmt.Errorf("HOLIDAY_COUNTRY: invalid Google Calendar country code %q", country)
		}
		prefix := "en."
		if country == "kz" {
			prefix = "ru."
		}
		calendarID = prefix + country + "#holiday@group.v.calendar.google.com"
	}

	return timeoff.Config{
		Location:    loc,
		Workdays:    workdays,
		StartMinute: start,
		EndMinute:   end,
		CalendarID:  calendarID,
		APIKey:      getenv("GOOGLE_API_KEY"),
	}, nil
}

func parseWorkTime(key, value string) (int, error) {
	if key == "WORK_END" && value == "24:00" {
		return 24 * 60, nil
	}
	t, err := time.Parse("15:04", value)
	if err != nil || t.Format("15:04") != value {
		return 0, fmt.Errorf("%s: expected HH:MM, got %q", key, value)
	}
	return t.Hour()*60 + t.Minute(), nil
}

func parseWorkdays(value string) ([7]bool, error) {
	days := [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}
	var selected [7]bool
	for _, day := range strings.Split(value, ",") {
		name := strings.ToLower(strings.TrimSpace(day))
		i := slices.Index(days[:], name)
		if i < 0 {
			return selected, fmt.Errorf("WORK_DAYS: invalid weekday %q", day)
		}
		selected[i] = true
	}
	return selected, nil
}
