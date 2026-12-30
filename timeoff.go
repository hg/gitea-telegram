package main

// isTimeOff + Google Calendar holidays. The zone is pinned in code
// (Asia/Almaty) with embedded tzdata, so no /etc/localtime mounts are
// needed. The holidays snapshot is swapped via atomic.Pointer so
// readers never race with refreshes.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync/atomic"
	"time"

	_ "time/tzdata"
)

type Holiday struct {
	From  time.Time // date only, midnight UTC
	To    time.Time // date only, midnight UTC, exclusive
	Title string
}

type HolidayStore struct {
	ptr atomic.Pointer[[]Holiday]
	loc *time.Location
}

func NewHolidayStore() *HolidayStore {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		loc = time.UTC
	}
	s := &HolidayStore{loc: loc}
	empty := []Holiday{}
	s.ptr.Store(&empty)
	return s
}

func (s *HolidayStore) Snapshot() []Holiday {
	p := s.ptr.Load()
	if p == nil {
		return nil
	}
	return *p
}

func (s *HolidayStore) IsTimeOff(now time.Time) bool {
	local := now.In(s.loc)

	if local.Weekday() == time.Saturday || local.Weekday() == time.Sunday {
		slog.Debug("day off found")
		return true
	}
	if local.Hour() < 8 || local.Hour() >= 19 {
		slog.Debug("outside of working hours")
		return true
	}
	today := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	for _, h := range s.Snapshot() {
		// Google all-day events: end date is exclusive.
		if !today.Before(h.From) && today.Before(h.To) {
			slog.Debug("holiday found", "title", h.Title)
			return true
		}
	}
	return false
}

type holidaysResponse struct {
	Kind     string `json:"kind"`
	TimeZone string `json:"timeZone"`
	Items    []struct {
		Kind    string `json:"kind"`
		Summary string `json:"summary"`
		Start   struct {
			Date string `json:"date"`
		} `json:"start"`
		End struct {
			Date string `json:"date"`
		} `json:"end"`
	} `json:"items"`
}

const holidaysURL = "https://www.googleapis.com/calendar/v3/calendars/ru.kz%23holiday%40group.v.calendar.google.com/events"

func loadHolidays(ctx context.Context, apiKey string, client *http.Client) ([]Holiday, error) {
	if apiKey == "" {
		return []Holiday{}, nil
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, holidaysURL+"?key="+apiKey, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("empty response")
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("holidays request failed with %d: %s", resp.StatusCode, string(raw))
	}
	var parsed holidaysResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]Holiday, 0, len(parsed.Items))
	for _, item := range parsed.Items {
		from, err1 := time.Parse("2006-01-02", item.Start.Date)
		to, err2 := time.Parse("2006-01-02", item.End.Date)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("invalid holiday dates: %q %q", item.Start.Date, item.End.Date)
		}
		out = append(out, Holiday{From: from, To: to, Title: item.Summary})
	}
	return out, nil
}

// UpdateOnce loads holidays and swaps the snapshot on success.
func (s *HolidayStore) UpdateOnce(ctx context.Context, apiKey string, client *http.Client) error {
	hs, err := loadHolidays(ctx, apiKey, client)
	if err != nil {
		return err
	}
	s.ptr.Store(&hs)
	return nil
}

// RunLoop refreshes holidays: every 2 weeks after a success, retry
// after 3 hours after a failure. firstDelay is the wait before the
// first reload (set from the initial load result in main).
func (s *HolidayStore) RunLoop(ctx context.Context, apiKey string, client *http.Client, firstDelay time.Duration) {
	delay := firstDelay
	for {
		if err := sleepCtx(ctx, delay); err != nil {
			return
		}
		if err := s.UpdateOnce(ctx, apiKey, client); err != nil {
			slog.Error("could not update holidays", "error", err)
			delay = 3 * time.Hour
		} else {
			delay = 2 * 7 * 24 * time.Hour
		}
	}
}
