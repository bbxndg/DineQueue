package queue

import (
	"errors"
	"mime"

	"dinequeue.local/api/internal/auth"
	"github.com/gofiber/fiber/v3"
)

// registerFloorSetup adds F-19 restaurant configuration routes. Role and session
// come from middleware; the service rechecks the explicit configuration grant.
func (h *HTTP) registerFloorSetup(router fiber.Router) {
	group := router.Group("/api/v1/host/restaurants", deadline, h.auth.Authenticate, h.auth.RequireRole("HOST"))
	group.Get("/", h.configurableRestaurants)
	group.Get("/:restaurantId/floor-configuration", h.floorConfiguration)
	group.Put("/:restaurantId/floor-configuration", h.auth.CSRF, h.updateFloorConfiguration)
}

func configurationError(c fiber.Ctx, err error) error {
	var ce ConfigError
	if errors.As(err, &ce) {
		return failure(c, ce.Status, ce.Code, ce.Message)
	}
	return seatingError(c, err)
}

func (h *HTTP) configurableRestaurants(c fiber.Ctx) error {
	user, _ := auth.Identity(c)
	restaurants, err := h.service.ConfigurableRestaurants(c.Context(), user)
	if err != nil {
		return configurationError(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(fiber.Map{"restaurants": restaurants})
}

func (h *HTTP) floorConfiguration(c fiber.Ctx) error {
	user, _ := auth.Identity(c)
	out, err := h.service.FloorConfiguration(c.Context(), user, c.Params("restaurantId"))
	if err != nil {
		return configurationError(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(out)
}

func (h *HTTP) updateFloorConfiguration(c fiber.Ctx) error {
	user, _ := auth.Identity(c)
	if media, _, err := mime.ParseMediaType(c.Get("Content-Type")); err != nil || media != "application/json" {
		return configurationError(c, invalidConfiguration("Send the layout as application/json."))
	}
	update, err := ParseFloorConfigurationUpdate(c.Body())
	if err != nil {
		return configurationError(c, err)
	}
	out, err := h.service.UpdateFloorConfiguration(c.Context(), user, c.Params("restaurantId"), update)
	if err != nil {
		return configurationError(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(out)
}

func (h *HTTP) enableSeating(c fiber.Ctx) error {
	var request EnableSeatingRequest
	if err := jsonSeating(c, &request); err != nil {
		return configurationError(c, err)
	}
	user, _ := auth.Identity(c)
	out, err := h.service.ActivateSeating(c.Context(), user, c.Params("queueId"), request)
	if err != nil {
		return configurationError(c, err)
	}
	c.Set("Cache-Control", "no-store")
	return c.JSON(out)
}
