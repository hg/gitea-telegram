package main

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func jsonHolidayClient(body string, status int, onRequest func(*http.Request)) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if onRequest != nil {
			onRequest(r)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
}

const newYearsEveCalendar = `{"items":[{"summary":"Holiday","start":{"date":"2026-12-31"},"end":{"date":"2027-01-01"}}]}`

func TestTimeOffUsesAlmatyWorkHoursAndCalendar(t *testing.T) {
	store := NewHolidayStore()
	client := jsonHolidayClient(newYearsEveCalendar, 200, func(req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Host != "www.googleapis.com" || req.URL.Query().Get("key") != "test-key" ||
			!strings.HasSuffix(req.URL.Path, "/ru.kz#holiday@group.v.calendar.google.com/events") {
			t.Errorf("calendar request = %s %s", req.Method, req.URL)
		}
	})
	if err := store.UpdateOnce(t.Context(), "test-key", client); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, utc string
		off       bool
	}{
		{"one minute before opening", "2026-12-30T02:59:00Z", true},
		{"opening at 08:00", "2026-12-30T03:00:00Z", false},
		{"one minute before closing", "2026-12-30T13:59:00Z", false},
		{"closing at 19:00", "2026-12-30T14:00:00Z", true},
		{"holiday during work hours", "2026-12-31T05:00:00Z", true},
		{"calendar end date is exclusive", "2027-01-01T05:00:00Z", false},
		{"weekend during work hours", "2027-01-02T05:00:00Z", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at, err := time.Parse(time.RFC3339, tc.utc)
			if err != nil {
				t.Fatal(err)
			}
			if got := store.IsTimeOff(at); got != tc.off {
				t.Errorf("IsTimeOff(%v) = %v, want %v", at, got, tc.off)
			}
		})
	}
}

func TestHolidayStoreKeepsCalendarWhenRefreshFails(t *testing.T) {
	store := NewHolidayStore()
	if err := store.UpdateOnce(t.Context(), "test-key", jsonHolidayClient(newYearsEveCalendar, 200, nil)); err != nil {
		t.Fatal(err)
	}
	// A partially valid feed must not replace the last known-good calendar.
	invalid := `{"items":[
		{"summary":"New event","start":{"date":"2027-01-07"},"end":{"date":"2027-01-08"}},
		{"summary":"Bad event","start":{"date":"2027-02-30"},"end":{"date":"2027-03-01"}}
	]}`
	if err := store.UpdateOnce(t.Context(), "test-key", jsonHolidayClient(invalid, 200, nil)); err == nil {
		t.Fatal("invalid holiday feed was accepted")
	}
	holiday := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC)
	newEvent := time.Date(2027, 1, 7, 5, 0, 0, 0, time.UTC)
	if !store.IsTimeOff(holiday) || store.IsTimeOff(newEvent) {
		t.Errorf("invalid update changed the active calendar: %+v", store.Snapshot())
	}
}

func TestHolidayRefreshRetriesThenReturnsToRegularSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const initialDelay = time.Minute
		ctx, cancel := context.WithTimeout(context.Background(), 15*24*time.Hour)
		defer cancel()
		store := NewHolidayStore()
		start := time.Now()
		var requests []time.Duration
		client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			requests = append(requests, time.Since(start))
			switch len(requests) {
			case 1:
				return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("unavailable"))}, nil
			case 3:
				cancel()
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(newYearsEveCalendar))}, nil
		})}

		store.RunLoop(ctx, "test-key", client, initialDelay)

		retry := initialDelay + 3*time.Hour
		want := []time.Duration{initialDelay, retry, retry + 14*24*time.Hour}
		if !slices.Equal(requests, want) {
			t.Errorf("refresh requests at %v, want %v", requests, want)
		}
		if holiday := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC); !store.IsTimeOff(holiday) {
			t.Error("successful retry did not publish the calendar")
		}
	})
}
