package timeoff

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	_ "time/tzdata"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonHolidayClient(body string, status int, onRequest func(*http.Request)) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if onRequest != nil {
			onRequest(r)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
}

const newYearsEveCalendar = `{"items":[{"summary":"Holiday","start":{"date":"2026-12-31"},"end":{"date":"2027-01-01"}}]}`

func almatySchedule(t *testing.T) *Schedule {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	return NewSchedule(Config{
		Location:    loc,
		Workdays:    [7]bool{false, true, true, true, true, true},
		StartMinute: 8 * 60,
		EndMinute:   19 * 60,
		CalendarID:  "ru.kz#holiday@group.v.calendar.google.com",
		APIKey:      "test-key",
	})
}

func TestTimeOffUsesAlmatyWorkHoursAndCalendar(t *testing.T) {
	schedule := almatySchedule(t)
	schedule.calendar.client = jsonHolidayClient(newYearsEveCalendar, 200, func(req *http.Request) {
		if req.Method != http.MethodGet || req.URL.Host != "www.googleapis.com" || req.URL.Query().Get("key") != "test-key" ||
			!strings.HasSuffix(req.URL.Path, "/ru.kz#holiday@group.v.calendar.google.com/events") {
			t.Errorf("calendar request = %s %s", req.Method, req.URL)
		}
	})
	if err := schedule.calendar.update(t.Context()); err != nil {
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
			if got := schedule.IsTimeOff(at); got != tc.off {
				t.Errorf("IsTimeOff(%v) = %v, want %v", at, got, tc.off)
			}
		})
	}
}

func TestHolidayCalendarKeepsDatesWhenRefreshFails(t *testing.T) {
	schedule := almatySchedule(t)
	schedule.calendar.client = jsonHolidayClient(newYearsEveCalendar, 200, nil)
	if err := schedule.calendar.update(t.Context()); err != nil {
		t.Fatal(err)
	}
	// A partially valid feed must not replace the last known-good calendar.
	invalid := `{"items":[
		{"summary":"New event","start":{"date":"2027-01-07"},"end":{"date":"2027-01-08"}},
		{"summary":"Bad event","start":{"date":"2027-02-30"},"end":{"date":"2027-03-01"}}
	]}`
	schedule.calendar.client = jsonHolidayClient(invalid, 200, nil)
	if err := schedule.calendar.update(t.Context()); err == nil {
		t.Fatal("invalid holiday feed was accepted")
	}
	holiday := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC)
	newEvent := time.Date(2027, 1, 7, 5, 0, 0, 0, time.UTC)
	if !schedule.IsTimeOff(holiday) || schedule.IsTimeOff(newEvent) {
		t.Error("invalid update changed the active calendar")
	}
}

func TestHolidayRefreshRetriesThenReturnsToRegularSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 15*24*time.Hour)
		defer cancel()
		schedule := almatySchedule(t)
		start := time.Now()
		var requests []time.Duration
		schedule.calendar.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			requests = append(requests, time.Since(start))
			switch len(requests) {
			case 1:
				return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader("unavailable"))}, nil
			case 3:
				cancel()
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(newYearsEveCalendar))}, nil
		})}

		schedule.LoadAndRefresh(ctx)
		if len(requests) != 1 {
			t.Fatalf("startup returned before the first request: %v", requests)
		}
		<-ctx.Done()
		synctest.Wait()

		retry := 3 * time.Hour
		want := []time.Duration{0, retry, retry + 14*24*time.Hour}
		if !slices.Equal(requests, want) {
			t.Errorf("refresh requests at %v, want %v", requests, want)
		}
		if holiday := time.Date(2026, 12, 31, 5, 0, 0, 0, time.UTC); !schedule.IsTimeOff(holiday) {
			t.Error("successful retry did not publish the calendar")
		}
	})
}

func TestCustomCalendarUsesLocalDateAndEscapesRequest(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	const calendarID = "custom+work#holidays@example.com"
	const apiKey = "test+key&value"
	schedule := NewSchedule(Config{
		Location:   loc,
		Workdays:   [7]bool{false, true, true, true, true, true},
		EndMinute:  24 * 60,
		CalendarID: calendarID,
		APIKey:     apiKey,
	})
	schedule.calendar.client = jsonHolidayClient(newYearsEveCalendar, 200, func(req *http.Request) {
		if req.URL.Path != "/calendar/v3/calendars/"+calendarID+"/events" || req.URL.Query().Get("key") != apiKey {
			t.Errorf("unexpected request: %s", req.URL)
		}
	})
	if err := schedule.calendar.update(t.Context()); err != nil {
		t.Fatal(err)
	}
	// New Year's Eve is still in effect until midnight in New York.
	localMidnight := time.Date(2027, 1, 1, 5, 0, 0, 0, time.UTC)
	if !schedule.IsTimeOff(localMidnight.Add(-time.Minute)) || schedule.IsTimeOff(localMidnight) {
		t.Error("holiday did not end at local midnight")
	}
}
