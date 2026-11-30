package queue

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"
	"time"
)

type operationQuery struct {
	From   string `json:"from"`
	To     string `json:"to"`
	ZoneID string `json:"zoneId"`
	Limit  int    `json:"-"`
	Cursor string `json:"-"`
}

type operationCursor struct {
	V       int    `json:"v"`
	At      string `json:"at"`
	Key     string `json:"key"`
	QueueID string `json:"queueId"`
	From    string `json:"from"`
	To      string `json:"to"`
	ZoneID  string `json:"zoneId"`
}

func parseOperationQuery(pairs [][2]string, history bool) (operationQuery, error) {
	q := operationQuery{Limit: 20}
	seen := map[string]bool{}
	for _, p := range pairs {
		if seen[p[0]] {
			return q, ErrValidation
		}
		seen[p[0]] = true
		switch p[0] {
		case "from":
			q.From = p[1]
		case "to":
			q.To = p[1]
		case "zoneId":
			if !canonicalID(p[1]) {
				return q, ErrValidation
			}
			q.ZoneID = strings.ToLower(p[1])
		case "limit":
			if !history {
				return q, ErrValidation
			}
			h, err := parseHistoryQuery([][2]string{{"limit", p[1]}})
			if err != nil {
				return q, err
			}
			q.Limit = h.Limit
		case "cursor":
			if !history || p[1] == "" || len(p[1]) > 512 {
				return q, ErrValidation
			}
			q.Cursor = p[1]
		default:
			return q, ErrValidation
		}
	}
	if _, _, err := operationWindow(q, "UTC"); err != nil {
		return q, err
	}
	return q, nil
}

// Count calendar dates before converting each local midnight independently.
func operationWindow(q operationQuery, timezone string) (time.Time, time.Time, error) {
	from, err := time.Parse(time.DateOnly, q.From)
	if err != nil {
		return time.Time{}, time.Time{}, ErrValidation
	}
	to, err := time.Parse(time.DateOnly, q.To)
	if err != nil || to.Before(from) || to.Sub(from) >= 31*24*time.Hour {
		return time.Time{}, time.Time{}, ErrValidation
	}
	loc, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, time.Time{}, ErrInvalidTimezone
	}
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	end := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	return start.UTC(), end.UTC(), nil
}

func decodeOperationCursor(value, queueID string, q operationQuery) (operationCursor, error) {
	var c operationCursor
	raw, err := base64.RawURLEncoding.Strict().DecodeString(value)
	if err != nil || base64.RawURLEncoding.EncodeToString(raw) != value {
		return c, ErrValidation
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := uniqueJSON(d); err != nil {
		return c, ErrValidation
	}
	if _, err := d.Token(); err != io.EOF {
		return c, ErrValidation
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil || c.V != 1 || c.QueueID != strings.ToLower(queueID) || c.From != q.From || c.To != q.To || c.ZoneID != q.ZoneID {
		return c, ErrValidation
	}
	at, err := time.Parse(historyCursorLayout, c.At)
	if err != nil || at.Format(historyCursorLayout) != c.At {
		return c, ErrValidation
	}
	parts := strings.Split(c.Key, ":")
	if len(parts) != 2 || (parts[0] != "EVENT" && parts[0] != "LEGACY_TICKET") || !canonicalID(parts[1]) || strings.ToLower(parts[1]) != parts[1] {
		return c, ErrValidation
	}
	return c, nil
}

func encodeOperationCursor(row OperationHistoryItem, queueID string, q operationQuery) string {
	c := operationCursor{V: 1, At: row.OccurredAt.UTC().Format(historyCursorLayout), Key: row.EventKey, QueueID: strings.ToLower(queueID), From: q.From, To: q.To, ZoneID: q.ZoneID}
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}
