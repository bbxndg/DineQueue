package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"regexp"
	"strings"

	"dinequeue.local/api/internal/auth"
	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// Sprint 3 Feat 6 / F-12: public now-serving display (S3-AC-08).
//
// Settings reuse the Feat 5 permission model: a write needs the queue grant and
// the restaurant configuration grant, plus CSRF/Origin (route middleware) and the
// current version. The public read is unauthenticated and returns a dedicated
// allowlisted DTO built from the display slug only; it never accepts a queue ID.

var displaySlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{2,63}$`)

// validDisplaySlug also refuses UUID-shaped slugs: a slug equal to a private queue
// (or any) ID would make a display discoverable from that ID.
func validDisplaySlug(slug string) bool {
	return displaySlug.MatchString(slug) && !canonicalID(slug)
}

const maxDisplayBody = 1024

var (
	errStaleSettings = ConfigError{409, "STALE_SETTINGS", "Display settings changed since you loaded them. Reload and try again."}
	errSlugTaken     = ConfigError{409, "DISPLAY_SLUG_TAKEN", "That display address is already used by another queue. Choose a different one."}
)

// DisplaySettingsView is the protected Host settings DTO. Version 0 means no
// settings row yet (display disabled by default).
type DisplaySettingsView struct {
	Enabled bool    `json:"enabled"`
	Slug    *string `json:"slug"`
	Version int64   `json:"version"`
}

type DisplaySettingsUpdate struct {
	ExpectedVersion int64
	Enabled         bool
	Slug            string
}

// PublicNowServing exposes code/status and the restaurant-local service date, never private IDs or clock timestamps.
type PublicNowServing struct {
	Tickets []PublicCalledTicket `json:"tickets"`
	Waiting []PublicCalledTicket `json:"waiting"`
}
type PublicCalledTicket struct {
	ServiceDate string `json:"serviceDate"`
	TicketCode  string `json:"ticketCode"`
	Status      string `json:"status"`
}

// ParseDisplaySettingsUpdate requires exactly expectedVersion (integer >= 0),
// enabled (boolean) and slug (valid string); duplicates/unknown keys are rejected.
func ParseDisplaySettingsUpdate(body []byte) (DisplaySettingsUpdate, error) {
	var out DisplaySettingsUpdate
	invalid := invalidConfiguration("Send expectedVersion, enabled and a valid display address.")
	if len(body) == 0 || len(body) > maxDisplayBody || bytes.TrimSpace(body)[0] != '{' {
		return out, invalid
	}
	d := json.NewDecoder(bytes.NewReader(body))
	if err := uniqueJSON(d); err != nil {
		return out, invalid
	}
	if _, err := d.Token(); err != io.EOF {
		return out, invalid
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || len(fields) != 3 || fields["expectedVersion"] == nil || fields["enabled"] == nil || fields["slug"] == nil {
		return out, invalid
	}
	version := strings.TrimSpace(string(fields["expectedVersion"]))
	if version == "" || strings.Trim(version, "0123456789") != "" || len(version) > 18 || (len(version) > 1 && version[0] == '0') {
		return out, invalid
	}
	if err := json.Unmarshal(fields["expectedVersion"], &out.ExpectedVersion); err != nil {
		return out, invalid
	}
	switch strings.TrimSpace(string(fields["enabled"])) {
	case "true":
		out.Enabled = true
	case "false":
	default:
		return out, invalid
	}
	if err := json.Unmarshal(fields["slug"], &out.Slug); err != nil || !validDisplaySlug(out.Slug) {
		return out, invalid
	}
	return out, nil
}

// displayScope checks role, queue grant and the restaurant configuration grant.
func (s *Service) displayScope(ctx context.Context, r *Repository, u auth.User, q string, lock bool) (string, error) {
	var restaurant []string
	if err := r.db.WithContext(ctx).Raw("SELECT restaurant_id FROM service_queues WHERE id=?", q).Scan(&restaurant).Error; err != nil {
		return "", err
	}
	if len(restaurant) != 1 {
		return "", auth.ErrForbidden
	}
	granted, err := r.hasConfigurationGrant(ctx, u, restaurant[0], lock)
	if err != nil {
		return "", err
	}
	if !granted {
		return "", auth.ErrForbidden
	}
	return restaurant[0], nil
}

func (r *Repository) displaySettings(ctx context.Context, q string, lock bool) (DisplaySettingsView, error) {
	query := "SELECT enabled,slug,version FROM queue_display_settings WHERE queue_id=?"
	if lock {
		query += " FOR UPDATE"
	}
	var rows []struct {
		Enabled bool
		Slug    string
		Version int64
	}
	if err := r.db.WithContext(ctx).Raw(query, q).Scan(&rows).Error; err != nil {
		return DisplaySettingsView{}, err
	}
	if len(rows) == 0 {
		return DisplaySettingsView{}, nil
	}
	slug := rows[0].Slug
	return DisplaySettingsView{Enabled: rows[0].Enabled, Slug: &slug, Version: rows[0].Version}, nil
}

// DisplaySettings is the protected read used by the Host settings page.
func (s *Service) DisplaySettings(ctx context.Context, u auth.User, q string) (DisplaySettingsView, error) {
	if err := authorizeHost(ctx, s.repository, u, q); err != nil {
		return DisplaySettingsView{}, err
	}
	q = strings.ToLower(q)
	if _, err := s.displayScope(ctx, s.repository, u, q, false); err != nil {
		return DisplaySettingsView{}, err
	}
	return s.repository.displaySettings(ctx, q, false)
}

// UpdateDisplaySettings writes settings with optimistic concurrency. The queue row
// lock serializes writers for one queue; the configuration grant is share-locked so
// a concurrent operator revocation serializes too. A duplicate slug is a 409.
func (s *Service) UpdateDisplaySettings(ctx context.Context, u auth.User, q string, update DisplaySettingsUpdate) (DisplaySettingsView, error) {
	var out DisplaySettingsView
	if err := authorizeHost(ctx, s.repository, u, q); err != nil {
		return out, err
	}
	q = strings.ToLower(q)
	if _, err := s.displayScope(ctx, s.repository, u, q, false); err != nil {
		return out, err
	}
	err := s.repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := NewRepository(tx)
		if err := lockAuthorizedQueue(ctx, r, u, q); err != nil {
			return err
		}
		if _, err := s.displayScope(ctx, r, u, q, true); err != nil {
			return err
		}
		current, err := r.displaySettings(ctx, q, true)
		if err != nil {
			return err
		}
		if current.Version != update.ExpectedVersion {
			return errStaleSettings
		}
		if current.Version == 0 {
			err = tx.Exec("INSERT INTO queue_display_settings(queue_id,slug,enabled,updated_by) VALUES (?,?,?,?)", q, update.Slug, update.Enabled, u.ID).Error
		} else {
			err = checked(tx.Exec(`UPDATE queue_display_settings SET slug=?,enabled=?,version=version+1,updated_by=?,updated_at=statement_timestamp()
 WHERE queue_id=? AND version=?`, update.Slug, update.Enabled, u.ID, q, update.ExpectedVersion), 1)
		}
		var pgError *pgconn.PgError
		if errors.As(err, &pgError) && pgError.Code == "23505" {
			return errSlugTaken
		}
		if err != nil {
			return err
		}
		out, err = r.displaySettings(ctx, q, false)
		if err != nil {
			return err
		}
		// Append-only audit in the same transaction (review #78): who changed what.
		var enabledBefore *bool
		if current.Version > 0 {
			enabledBefore = &current.Enabled
		}
		return tx.Exec(`INSERT INTO queue_display_audit(id,queue_id,actor_id,version,enabled_before,slug_before,enabled_after,slug_after)
 VALUES (?,?,?,?,?,?,?,?)`, uuid.NewString(), q, u.ID, out.Version, enabledBefore, current.Slug, out.Enabled, *out.Slug).Error
	})
	if err != nil {
		return DisplaySettingsView{}, err
	}
	return out, nil
}

// NowServing returns current calls (latest first) and waiting codes (join order).
// Unknown and disabled slugs are indistinguishable (404); one statement gives a
// consistent snapshot of the setting and the calls.
func (s *Service) NowServing(ctx context.Context, slug string) (PublicNowServing, error) {
	out := PublicNowServing{Tickets: []PublicCalledTicket{}, Waiting: []PublicCalledTicket{}}
	if !validDisplaySlug(slug) {
		return out, ErrValidation
	}
	var rows []struct {
		TicketPrefix   string
		SequenceNumber *int
		Status         string
		ServiceDate    string
	}
	err := s.repository.db.WithContext(ctx).Raw(`SELECT q.ticket_prefix, e.sequence_number, e.status, e.service_date::text AS service_date
 FROM queue_display_settings d JOIN service_queues q ON q.id=d.queue_id
 LEFT JOIN queue_entries e ON e.queue_id=d.queue_id AND e.status IN ('CALLED','WAITING')
 WHERE d.slug=? AND d.enabled ORDER BY CASE WHEN e.status='CALLED' THEN 0 ELSE 1 END,
 CASE WHEN e.status='CALLED' THEN e.called_at END DESC,
 CASE WHEN e.status='WAITING' THEN e.joined_at END ASC, e.id ASC`, slug).Scan(&rows).Error
	if err != nil {
		return out, err
	}
	if len(rows) == 0 {
		return out, ErrNotFound
	}
	for _, row := range rows {
		if row.SequenceNumber != nil {
			ticket := PublicCalledTicket{ServiceDate: row.ServiceDate, TicketCode: TicketCode(row.TicketPrefix, *row.SequenceNumber), Status: row.Status}
			if row.Status == "CALLED" {
				out.Tickets = append(out.Tickets, ticket)
			} else {
				out.Waiting = append(out.Waiting, ticket)
			}
		}
	}
	return out, nil
}

func (h *HTTP) registerPublic(router fiber.Router) {
	// No Authenticate: public, cookie-independent. The same deadline applies, plus
	// a per-IP limit because this is the only unauthenticated database read.
	public := router.Group("/api/v1/public", h.public.middleware, deadline)
	public.Get("/displays/:slug/now-serving", h.nowServing)
}

func (h *HTTP) nowServing(c fiber.Ctx) error {
	c.Set("Cache-Control", "no-store")
	out, err := h.service.NowServing(c.Context(), c.Params("slug"))
	switch {
	case errors.Is(err, ErrValidation):
		return failure(c, 400, "VALIDATION_ERROR", "Invalid display address.")
	case errors.Is(err, ErrNotFound):
		return failure(c, 404, "NOT_FOUND", "Display not found.")
	case err != nil:
		return err
	}
	return c.JSON(out)
}

func (h *HTTP) displaySettings(c fiber.Ctx) error {
	user, _ := auth.Identity(c)
	out, err := h.service.DisplaySettings(c.Context(), user, c.Params("queueId"))
	if err != nil {
		return configurationError(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(out)
}

func (h *HTTP) updateDisplaySettings(c fiber.Ctx) error {
	user, _ := auth.Identity(c)
	if media, _, err := mime.ParseMediaType(c.Get("Content-Type")); err != nil || media != "application/json" {
		return configurationError(c, invalidConfiguration("Send display settings as application/json."))
	}
	update, err := ParseDisplaySettingsUpdate(c.Body())
	if err != nil {
		return configurationError(c, err)
	}
	out, err := h.service.UpdateDisplaySettings(c.Context(), user, c.Params("queueId"), update)
	if err != nil {
		return configurationError(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(out)
}
