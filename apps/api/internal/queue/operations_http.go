package queue

import (
	"dinequeue.local/api/internal/auth"
	"errors"
	"github.com/gofiber/fiber/v3"
)

func (h *HTTP) operationsHistory(c fiber.Ctx) error { return h.operationsRead(c, true) }
func (h *HTTP) operationsReport(c fiber.Ctx) error  { return h.operationsRead(c, false) }
func (h *HTTP) operationsRead(c fiber.Ctx, history bool) error {
	c.Set("Cache-Control", "no-store")
	var pairs [][2]string
	for key, value := range c.Request().URI().QueryArgs().All() {
		pairs = append(pairs, [2]string{string(key), string(value)})
	}
	q, err := parseOperationQuery(pairs, history)
	if err != nil {
		return operationError(c, err)
	}
	user, ok := auth.Identity(c)
	if !ok {
		return failure(c, 401, "UNAUTHENTICATED", "Please sign in.")
	}
	if history {
		page, err := h.service.OperationsHistory(c.Context(), user, c.Params("queueId"), q)
		if err != nil {
			return operationError(c, err)
		}
		return c.JSON(page)
	}
	report, err := h.service.OperationsReport(c.Context(), user, c.Params("queueId"), q)
	if err != nil {
		return operationError(c, err)
	}
	return c.JSON(report)
}

func operationError(c fiber.Ctx, err error) error {
	if errors.Is(err, ErrValidation) {
		return failure(c, 400, "VALIDATION_ERROR", "Use valid filters and an inclusive date range of at most 31 days.")
	}
	return hostError(c, err)
}
