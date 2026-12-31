// Package timeoff evaluates a local work schedule with optional calendar holidays.
package timeoff

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

type Config struct {
	Location    *time.Location
	Workdays    [7]bool // Indexed by time.Weekday.
	StartMinute int     // Minutes since local midnight, inclusive.
	EndMinute   int     // Minutes since local midnight, exclusive.
	CalendarID  string
	APIKey      string
}

type Schedule struct {
	location    *time.Location
	workdays    [7]bool
	startMinute int
	endMinute   int
	calendar    *holidayCalendar
}

func NewSchedule(cfg Config) *Schedule {
	s := &Schedule{
		location:    cfg.Location,
		workdays:    cfg.Workdays,
		startMinute: cfg.StartMinute,
		endMinute:   cfg.EndMinute,
	}
	if cfg.APIKey != "" {
		s.calendar = &holidayCalendar{
			id:     cfg.CalendarID,
			apiKey: cfg.APIKey,
			client: &http.Client{Timeout: 30 * time.Second},
		}
	}
	return s
}

// LoadAndRefresh attempts the first calendar load synchronously, then
// refreshes it in the background until ctx is cancelled.
func (s *Schedule) LoadAndRefresh(ctx context.Context) {
	if s.calendar != nil {
		delay := s.calendar.refresh(ctx)
		go s.calendar.run(ctx, delay)
	}
}

func (s *Schedule) IsTimeOff(now time.Time) bool {
	local := now.In(s.location)
	if !s.workdays[local.Weekday()] {
		slog.Debug("day off found")
		return true
	}
	minute := local.Hour()*60 + local.Minute()
	if minute < s.startMinute || minute >= s.endMinute {
		slog.Debug("outside of working hours")
		return true
	}
	// Compare the local date with Google's date-only values.
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	return s.calendar != nil && s.calendar.isHoliday(today)
}
