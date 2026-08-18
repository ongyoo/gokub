package example

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"github.com/acme/demo/pkg/api"
	"github.com/acme/demo/pkg/utils"
	"github.com/acme/demo/pkg/validator"
)

// Handler exposes the Example HTTP endpoints.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the Example service.
func NewHandler(service Service) Handler {
	return Handler{service: service}
}

// List godoc
// @Summary  List Example records
// @Tags     example
// @Produce  json
// @Param    page      query  int     false  "page number"
// @Param    pageSize  query  int     false  "page size"
// @Param    search    query  string  false  "search term"
// @Success  200  {object}  api.PaginatedContent[[]Example]
// @Router   /examples [get]
func (h Handler) List(c *gin.Context) {
	page := utils.Atoi(c.Query("page"), 1)
	pageSize := utils.Atoi(c.Query("pageSize"), 20)
	items, total, err := h.service.List(c.Request.Context(), Query{Page: page, PageSize: pageSize, Search: c.Query("search")})
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.PaginatedContent[[]Example]{
		APIResponse: api.APIResponse[[]Example]{Success: true, Result: items},
		Total:       total,
		Page:        int64(page),
		PerPage:     int64(pageSize),
		TotalPage:   totalPages(total, pageSize),
	})
}

// Create godoc
// @Summary  Create a Example
// @Tags     example
// @Accept   json
// @Produce  json
// @Param    body  body  exampleRequest  true  "payload"
// @Success  201  {object}  api.APIResponse[Example]
// @Failure  400  {object}  api.APIError
// @Router   /examples [post]
func (h Handler) Create(c *gin.Context) {
	var req exampleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := validator.Struct(req); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	item := Example{Name: req.Name, Price: req.Price}
	if err := h.service.Create(c.Request.Context(), &item); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, api.APIResponse[Example]{Success: true, Result: item})
}

// Get godoc
// @Summary  Get a Example by id
// @Tags     example
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[Example]
// @Failure  404  {object}  api.APIError
// @Router   /examples/{id} [get]
func (h Handler) Get(c *gin.Context) {
	id := c.Param("id")
	item, err := h.service.Get(c.Request.Context(), id)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.APIResponse[Example]{Success: true, Result: *item})
}

// Update godoc
// @Summary  Update a Example
// @Tags     example
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[Example]
// @Failure  400  {object}  api.APIError
// @Router   /examples/{id} [patch]
func (h Handler) Update(c *gin.Context) {
	id := c.Param("id")
	var updates map[string]any
	if err := c.ShouldBindJSON(&updates); err != nil {
		fail(c, http.StatusBadRequest, err.Error())
		return
	}
	if len(updates) == 0 {
		fail(c, http.StatusBadRequest, "no fields to update")
		return
	}
	item, err := h.service.Update(c.Request.Context(), id, updates)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.APIResponse[Example]{Success: true, Result: *item})
}

// Delete godoc
// @Summary  Delete a Example
// @Tags     example
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /examples/{id} [delete]
func (h Handler) Delete(c *gin.Context) {
	id := c.Param("id")
	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.APIMessage{Success: true, Message: "deleted"})
}

// respondError maps a service error to an HTTP response, translating a
// not-found sentinel to 404 and hiding any other internal error behind a
// generic 500 (the real error is logged, never returned to the client).
func respondError(c *gin.Context, err error) {
	if errors.Is(err, ErrNotFound) {
		fail(c, http.StatusNotFound, "not found")
		return
	}
	logrus.WithError(err).Error("example request failed")
	fail(c, http.StatusInternalServerError, "internal server error")
}

func fail(c *gin.Context, status int, message string) {
	c.JSON(status, api.APIError{ErrorCode: http.StatusText(status), Message: message})
}

func totalPages(total int64, pageSize int) int64 {
	if pageSize <= 0 {
		return 0
	}
	return (total + int64(pageSize) - 1) / int64(pageSize)
}
