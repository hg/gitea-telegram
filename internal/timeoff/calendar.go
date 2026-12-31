package timeoff

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
)

type holiday struct {
	from  time.Time // Date only, represented as midnight UTC.
	to    time.Time // Exclusive.
	title string
}

type holidayCalendar struct {
	id     string
	apiKey string
	client *http.Client
	dates  atomic.Pointer[[]holiday] // The published snapshot is immutable.
}

func (c *holidayCalendar) isHoliday(today time.Time) bool {
	dates := c.dates.Load()
	if dates == nil {
		return false
	}
	for _, day := range *dates {
		if !today.Before(day.from) && today.Before(day.to) {
			slog.Debug("holiday found", "title", day.title)
			return true
		}
	}
	return false
}

type calendarEvents struct {
	Items []struct {
		Summary string `json:"summary"`
		Start   struct {
			Date string `json:"date"`
		} `json:"start"`
		End struct {
			Date string `json:"date"`
		} `json:"end"`
	} `json:"items"`
}

func (c *holidayCalendar) update(ctx context.Context) error {
	const calendarsURL = "https://www.googleapis.com/calendar/v3/calendars/"
	query := url.Values{"key": {c.apiKey}}
	endpoint := calendarsURL + url.PathEscape(c.id) + "/events?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return fmt.Errorf("empty response")
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return fmt.Errorf("holidays request failed with %d: %s", resp.StatusCode, raw)
	}
	var events calendarEvents
	if err := json.Unmarshal(raw, &events); err != nil {
		return err
	}
	dates := make([]holiday, 0, len(events.Items))
	for _, event := range events.Items {
		from, fromErr := time.Parse(time.DateOnly, event.Start.Date)
		to, toErr := time.Parse(time.DateOnly, event.End.Date)
		if fromErr != nil || toErr != nil {
			return fmt.Errorf("invalid holiday dates: %q %q", event.Start.Date, event.End.Date)
		}
		dates = append(dates, holiday{from: from, to: to, title: event.Summary})
	}
	c.dates.Store(&dates)
	return nil
}

func (c *holidayCalendar) refresh(ctx context.Context) time.Duration {
	if err := c.update(ctx); err != nil {
		slog.Error("could not update holidays", "error", err)
		return 3 * time.Hour
	}
	return 14 * 24 * time.Hour
}

func (c *holidayCalendar) run(ctx context.Context, delay time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
			delay = c.refresh(ctx)
		}
	}
}
