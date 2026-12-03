package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"strings"

	"dinequeue.local/api/internal/auth"
	"github.com/gofiber/fiber/v3"
	"gorm.io/gorm"
)

func validHostCancelReason(reason string) bool {
	return reason == "CUSTOMER_LEFT" || reason == "CUSTOMER_REQUEST" || reason == "QUEUE_CLEANUP"
}

// The bounded, exact body accepts a reason enum, never an actor ID or free text.
func ParseHostCancelReason(body []byte) (string, error) {
	if len(body) == 0 || len(body) > 1024 {
		return "", ErrValidation
	}
	d := json.NewDecoder(bytes.NewReader(body))
	if uniqueJSON(d) != nil {
		return "", ErrValidation
	}
	if _, err := d.Token(); err != io.EOF {
		return "", ErrValidation
	}
	m, ok := jsonFields(body)
	if !ok || !exactFields(m, "reasonCode") {
		return "", ErrValidation
	}
	reason, ok := jsonString(m["reasonCode"])
	if !ok || !validHostCancelReason(reason) {
		return "", ErrValidation
	}
	return reason, nil
}

// HostCancel shares queue -> entry locking with customer cancellation/readiness.
// Call/hold takes that same queue lock after the floor lock. No floor lock is
// acquired here, so there is no reversed lock order. Actor comes from the session.
func (s *Service) HostCancel(ctx context.Context, u auth.User, q, id, reason string) (HostEntry, error) {
	var out HostEntry
	if err := authorizeHost(ctx, s.repository, u, q); err != nil {
		return out, err
	}
	if !canonicalID(id) {
		return out, ErrNotFound
	}
	if !validHostCancelReason(reason) {
		return out, ErrValidation
	}
	q, id = strings.ToLower(q), strings.ToLower(id)
	err := s.repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		r := NewRepository(tx)
		if err := lockAuthorizedQueue(ctx, r, u, q); err != nil {
			return err
		}
		rows, err := r.entryForUpdate(ctx, q, id)
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			return ErrNotFound
		}
		row := rows[0]
		if row.Status != "WAITING" {
			return ErrInvalidTransition
		}
		active, err := r.hasLiveSeatingForEntry(ctx, q, id)
		if err != nil {
			return err
		}
		if active {
			return ErrInvalidTransition
		}
		at := s.transitionTime(row.JoinedAt)
		if err := r.markHostCancelled(ctx, q, id, u.ID, reason, at); err != nil {
			return err
		}
		if err := r.event(q, id, nil, &u.ID, "HOST_CANCEL", "WAITING", "CANCELLED", map[string]any{"reasonCode": reason}, at); err != nil {
			return err
		}
		row.Status = "CANCELLED"
		out = hostEntryFromRow(row)
		return nil
	})
	return out, err
}

func (h *HTTP) hostCancel(c fiber.Ctx) error {
	media, _, err := mime.ParseMediaType(c.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return failure(c, 400, "VALIDATION_ERROR", "Send a cancellation reason as JSON.")
	}
	reason, err := ParseHostCancelReason(c.Body())
	if err != nil {
		return failure(c, 400, "VALIDATION_ERROR", "Choose a valid cancellation reason.")
	}
	u, _ := auth.Identity(c)
	out, err := h.service.HostCancel(c.Context(), u, c.Params("queueId"), c.Params("entryId"), reason)
	if errors.Is(err, ErrInvalidTransition) {
		return failure(c, 409, "INVALID_TRANSITION", "Only a waiting ticket can be cancelled. Refresh the queue.")
	}
	if errors.Is(err, ErrValidation) {
		return failure(c, 400, "VALIDATION_ERROR", "Choose a valid cancellation reason.")
	}
	if err != nil {
		return hostError(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(out)
}
