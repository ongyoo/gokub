package generator

import "fmt"

// kitResultFile returns pkg/result: a tiny Result (Either) type plus an
// HTTPError for client failures funneled through the handler's respond.
func kitResultFile() string {
	return `package result

// Result carries either a success value or an error.
type Result[T any] struct {
	val T
	err error
}

// Ok wraps a success value.
func Ok[T any](v T) Result[T] { return Result[T]{val: v} }

// Err wraps a failure.
func Err[T any](e error) Result[T] { return Result[T]{err: e} }

// Lift adapts an idiomatic (T, error) return into a Result — the bridge from
// normal Go code, so no FlatMap2/FlatMap3-style arity helpers are needed.
func Lift[T any](v T, err error) Result[T] {
	if err != nil {
		return Err[T](err)
	}
	return Ok(v)
}

// Unwrap exposes the underlying value and error.
func (r Result[T]) Unwrap() (T, error) { return r.val, r.err }

// Map transforms a success value with a pure function.
func Map[T, U any](r Result[T], f func(T) U) Result[U] {
	if r.err != nil {
		return Err[U](r.err)
	}
	return Ok(f(r.val))
}

// FlatMap chains a step that can itself fail.
func FlatMap[T, U any](r Result[T], f func(T) Result[U]) Result[U] {
	if r.err != nil {
		return Err[U](r.err)
	}
	return f(r.val)
}

// HTTPError carries an HTTP status for a client error funneled through respond.
type HTTPError struct {
	Status  int
	Message string
}

func (e HTTPError) Error() string { return e.Message }

// BadRequest wraps a client input error as a 400.
func BadRequest(msg string) error { return HTTPError{Status: 400, Message: msg} }
`
}

// kitResultHandler returns a Result/railway-style handler for the framework.
func kitResultHandler(module, framework, domain, typeName, assign string) string {
	switch framework {
	case "fiber":
		return kitResultHandlerFiberV3(module, domain, typeName, assign)
	case "fiber-v2":
		return kitResultHandlerFiberV2(module, domain, typeName, assign)
	case "echo":
		return kitResultHandlerEcho(module, domain, typeName, assign)
	default:
		return kitResultHandlerGin(module, domain, typeName, assign)
	}
}

func kitResultHandlerFiberV2(module, domain, typeName, assign string) string {
	return fmt.Sprintf(`package %[2]s

import (
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v2"
	"github.com/sirupsen/logrus"

	"%[1]s/pkg/api"
	"%[1]s/pkg/result"
	"%[1]s/pkg/utils"
	"%[1]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints in the Result (railway) style.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler { return Handler{service: service} }

// List godoc
// @Summary  List %[3]s records
// @Tags     %[2]s
// @Produce  json
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[2]ss [get]
func (h Handler) List(c *fiber.Ctx) error {
	q := Query{Page: utils.Atoi(c.Query("page"), 1), PageSize: utils.Atoi(c.Query("pageSize"), 20), Search: c.Query("search")}
	items, total, err := h.service.List(c.Context(), q)
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.PaginatedContent[[]%[3]s]{
		APIResponse: api.APIResponse[[]%[3]s]{Success: true, Result: items},
		Total:       total,
		Page:        int64(q.Page),
		PerPage:     int64(q.PageSize),
		TotalPage:   totalPages(total, q.PageSize),
	})
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss [post]
func (h Handler) Create(c *fiber.Ctx) error {
	created := result.FlatMap(parse%[3]sBody(c), func(req %[4]s) result.Result[%[3]s] {
		item := %[3]s{%[5]s}
		if err := h.service.Create(c.Context(), &item); err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(item)
	})
	return respond(c, http.StatusCreated, created)
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[2]ss/{id} [get]
func (h Handler) Get(c *fiber.Ctx) error {
	got := result.FlatMap(parseID(c), func(id string) result.Result[%[3]s] {
		item, err := h.service.Get(c.Context(), id)
		if err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(*item)
	})
	return respond(c, http.StatusOK, got)
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss/{id} [patch]
func (h Handler) Update(c *fiber.Ctx) error {
	updated := result.FlatMap(parseID(c), func(id string) result.Result[%[3]s] {
		var updates map[string]any
		if err := c.BodyParser(&updates); err != nil {
			return result.Err[%[3]s](result.BadRequest(err.Error()))
		}
		if len(updates) == 0 {
			return result.Err[%[3]s](result.BadRequest("no fields to update"))
		}
		item, err := h.service.Update(c.Context(), id, updates)
		if err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(*item)
	})
	return respond(c, http.StatusOK, updated)
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[2]ss/{id} [delete]
func (h Handler) Delete(c *fiber.Ctx) error {
	id, err := parseID(c).Unwrap()
	if err != nil {
		return respondError(c, err)
	}
	if err := h.service.Delete(c.Context(), id); err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.APIMessage{Success: true, Message: "deleted"})
}

func parse%[3]sBody(c *fiber.Ctx) result.Result[%[4]s] {
	var req %[4]s
	if err := c.BodyParser(&req); err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	if err := validator.Struct(req); err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	return result.Ok(req)
}

func parseID(c *fiber.Ctx) result.Result[string] {
	id := c.Params("id")
	if id == "" {
		return result.Err[string](result.BadRequest("id is required"))
	}
	return result.Ok(id)
}

// respond writes a success value (wrapped in the API envelope) or funnels the
// error through respondError.
func respond[T any](c *fiber.Ctx, status int, r result.Result[T]) error {
	v, err := r.Unwrap()
	if err != nil {
		return respondError(c, err)
	}
	return c.Status(status).JSON(api.APIResponse[T]{Success: true, Result: v})
}

// respondError maps an error to an HTTP response: an explicit HTTPError keeps
// its status, a not-found sentinel becomes 404, anything else is a generic 500
// (the real error is logged, never returned to the client).
func respondError(c *fiber.Ctx, err error) error {
	var he result.HTTPError
	switch {
	case errors.As(err, &he):
		return fail(c, he.Status, he.Message)
	case errors.Is(err, ErrNotFound):
		return fail(c, http.StatusNotFound, "not found")
	default:
		logrus.WithError(err).Error("%[2]s request failed")
		return fail(c, http.StatusInternalServerError, "internal server error")
	}
}

func fail(c *fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(api.APIError{ErrorCode: http.StatusText(status), Message: message})
}

func totalPages(total int64, pageSize int) int64 {
	if pageSize <= 0 {
		return 0
	}
	return (total + int64(pageSize) - 1) / int64(pageSize)
}
`, module, domain, typeName, requestTypeName(typeName), assign)
}

func kitResultHandlerFiberV3(module, domain, typeName, assign string) string {
	return fmt.Sprintf(`package %[2]s

import (
	"errors"
	"net/http"

	"github.com/gofiber/fiber/v3"
	"github.com/sirupsen/logrus"

	"%[1]s/pkg/api"
	"%[1]s/pkg/result"
	"%[1]s/pkg/utils"
	"%[1]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints in the Result (railway) style.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler { return Handler{service: service} }

// List godoc
// @Summary  List %[3]s records
// @Tags     %[2]s
// @Produce  json
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[2]ss [get]
func (h Handler) List(c fiber.Ctx) error {
	q := Query{Page: utils.Atoi(c.Query("page"), 1), PageSize: utils.Atoi(c.Query("pageSize"), 20), Search: c.Query("search")}
	items, total, err := h.service.List(c.Context(), q)
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.PaginatedContent[[]%[3]s]{
		APIResponse: api.APIResponse[[]%[3]s]{Success: true, Result: items},
		Total:       total,
		Page:        int64(q.Page),
		PerPage:     int64(q.PageSize),
		TotalPage:   totalPages(total, q.PageSize),
	})
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss [post]
func (h Handler) Create(c fiber.Ctx) error {
	created := result.FlatMap(parse%[3]sBody(c), func(req %[4]s) result.Result[%[3]s] {
		item := %[3]s{%[5]s}
		if err := h.service.Create(c.Context(), &item); err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(item)
	})
	return respond(c, http.StatusCreated, created)
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[2]ss/{id} [get]
func (h Handler) Get(c fiber.Ctx) error {
	got := result.FlatMap(parseID(c), func(id string) result.Result[%[3]s] {
		item, err := h.service.Get(c.Context(), id)
		if err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(*item)
	})
	return respond(c, http.StatusOK, got)
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss/{id} [patch]
func (h Handler) Update(c fiber.Ctx) error {
	updated := result.FlatMap(parseID(c), func(id string) result.Result[%[3]s] {
		var updates map[string]any
		if err := c.Bind().Body(&updates); err != nil {
			return result.Err[%[3]s](result.BadRequest(err.Error()))
		}
		if len(updates) == 0 {
			return result.Err[%[3]s](result.BadRequest("no fields to update"))
		}
		item, err := h.service.Update(c.Context(), id, updates)
		if err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(*item)
	})
	return respond(c, http.StatusOK, updated)
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[2]ss/{id} [delete]
func (h Handler) Delete(c fiber.Ctx) error {
	id, err := parseID(c).Unwrap()
	if err != nil {
		return respondError(c, err)
	}
	if err := h.service.Delete(c.Context(), id); err != nil {
		return respondError(c, err)
	}
	return c.JSON(api.APIMessage{Success: true, Message: "deleted"})
}

func parse%[3]sBody(c fiber.Ctx) result.Result[%[4]s] {
	var req %[4]s
	if err := c.Bind().Body(&req); err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	if err := validator.Struct(req); err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	return result.Ok(req)
}

func parseID(c fiber.Ctx) result.Result[string] {
	id := c.Params("id")
	if id == "" {
		return result.Err[string](result.BadRequest("id is required"))
	}
	return result.Ok(id)
}

func respond[T any](c fiber.Ctx, status int, r result.Result[T]) error {
	v, err := r.Unwrap()
	if err != nil {
		return respondError(c, err)
	}
	return c.Status(status).JSON(api.APIResponse[T]{Success: true, Result: v})
}

func respondError(c fiber.Ctx, err error) error {
	var he result.HTTPError
	switch {
	case errors.As(err, &he):
		return fail(c, he.Status, he.Message)
	case errors.Is(err, ErrNotFound):
		return fail(c, http.StatusNotFound, "not found")
	default:
		logrus.WithError(err).Error("%[2]s request failed")
		return fail(c, http.StatusInternalServerError, "internal server error")
	}
}

func fail(c fiber.Ctx, status int, message string) error {
	return c.Status(status).JSON(api.APIError{ErrorCode: http.StatusText(status), Message: message})
}

func totalPages(total int64, pageSize int) int64 {
	if pageSize <= 0 {
		return 0
	}
	return (total + int64(pageSize) - 1) / int64(pageSize)
}
`, module, domain, typeName, requestTypeName(typeName), assign)
}

func kitResultHandlerEcho(module, domain, typeName, assign string) string {
	return fmt.Sprintf(`package %[2]s

import (
	"errors"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/sirupsen/logrus"

	"%[1]s/pkg/api"
	"%[1]s/pkg/result"
	"%[1]s/pkg/utils"
	"%[1]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints in the Result (railway) style.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler { return Handler{service: service} }

// List godoc
// @Summary  List %[3]s records
// @Tags     %[2]s
// @Produce  json
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[2]ss [get]
func (h Handler) List(c echo.Context) error {
	q := Query{Page: utils.Atoi(c.QueryParam("page"), 1), PageSize: utils.Atoi(c.QueryParam("pageSize"), 20), Search: c.QueryParam("search")}
	items, total, err := h.service.List(c.Request().Context(), q)
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(http.StatusOK, api.PaginatedContent[[]%[3]s]{
		APIResponse: api.APIResponse[[]%[3]s]{Success: true, Result: items},
		Total:       total,
		Page:        int64(q.Page),
		PerPage:     int64(q.PageSize),
		TotalPage:   totalPages(total, q.PageSize),
	})
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss [post]
func (h Handler) Create(c echo.Context) error {
	created := result.FlatMap(parse%[3]sBody(c), func(req %[4]s) result.Result[%[3]s] {
		item := %[3]s{%[5]s}
		if err := h.service.Create(c.Request().Context(), &item); err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(item)
	})
	return respond(c, http.StatusCreated, created)
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[2]ss/{id} [get]
func (h Handler) Get(c echo.Context) error {
	got := result.FlatMap(parseID(c), func(id string) result.Result[%[3]s] {
		item, err := h.service.Get(c.Request().Context(), id)
		if err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(*item)
	})
	return respond(c, http.StatusOK, got)
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss/{id} [patch]
func (h Handler) Update(c echo.Context) error {
	updated := result.FlatMap(parseID(c), func(id string) result.Result[%[3]s] {
		var updates map[string]any
		if err := c.Bind(&updates); err != nil {
			return result.Err[%[3]s](result.BadRequest(err.Error()))
		}
		if len(updates) == 0 {
			return result.Err[%[3]s](result.BadRequest("no fields to update"))
		}
		item, err := h.service.Update(c.Request().Context(), id, updates)
		if err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(*item)
	})
	return respond(c, http.StatusOK, updated)
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[2]ss/{id} [delete]
func (h Handler) Delete(c echo.Context) error {
	id, err := parseID(c).Unwrap()
	if err != nil {
		return respondError(c, err)
	}
	if err := h.service.Delete(c.Request().Context(), id); err != nil {
		return respondError(c, err)
	}
	return c.JSON(http.StatusOK, api.APIMessage{Success: true, Message: "deleted"})
}

func parse%[3]sBody(c echo.Context) result.Result[%[4]s] {
	var req %[4]s
	if err := c.Bind(&req); err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	if err := validator.Struct(req); err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	return result.Ok(req)
}

func parseID(c echo.Context) result.Result[string] {
	id := c.Param("id")
	if id == "" {
		return result.Err[string](result.BadRequest("id is required"))
	}
	return result.Ok(id)
}

func respond[T any](c echo.Context, status int, r result.Result[T]) error {
	v, err := r.Unwrap()
	if err != nil {
		return respondError(c, err)
	}
	return c.JSON(status, api.APIResponse[T]{Success: true, Result: v})
}

func respondError(c echo.Context, err error) error {
	var he result.HTTPError
	switch {
	case errors.As(err, &he):
		return fail(c, he.Status, he.Message)
	case errors.Is(err, ErrNotFound):
		return fail(c, http.StatusNotFound, "not found")
	default:
		logrus.WithError(err).Error("%[2]s request failed")
		return fail(c, http.StatusInternalServerError, "internal server error")
	}
}

func fail(c echo.Context, status int, message string) error {
	return c.JSON(status, api.APIError{ErrorCode: http.StatusText(status), Message: message})
}

func totalPages(total int64, pageSize int) int64 {
	if pageSize <= 0 {
		return 0
	}
	return (total + int64(pageSize) - 1) / int64(pageSize)
}
`, module, domain, typeName, requestTypeName(typeName), assign)
}

func kitResultHandlerGin(module, domain, typeName, assign string) string {
	return fmt.Sprintf(`package %[2]s

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"%[1]s/pkg/api"
	"%[1]s/pkg/result"
	"%[1]s/pkg/utils"
	"%[1]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints in the Result (railway) style.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler { return Handler{service: service} }

// List godoc
// @Summary  List %[3]s records
// @Tags     %[2]s
// @Produce  json
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[2]ss [get]
func (h Handler) List(c *gin.Context) {
	q := Query{Page: utils.Atoi(c.Query("page"), 1), PageSize: utils.Atoi(c.Query("pageSize"), 20), Search: c.Query("search")}
	items, total, err := h.service.List(c.Request.Context(), q)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.PaginatedContent[[]%[3]s]{
		APIResponse: api.APIResponse[[]%[3]s]{Success: true, Result: items},
		Total:       total,
		Page:        int64(q.Page),
		PerPage:     int64(q.PageSize),
		TotalPage:   totalPages(total, q.PageSize),
	})
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss [post]
func (h Handler) Create(c *gin.Context) {
	created := result.FlatMap(parse%[3]sBody(c), func(req %[4]s) result.Result[%[3]s] {
		item := %[3]s{%[5]s}
		if err := h.service.Create(c.Request.Context(), &item); err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(item)
	})
	respond(c, http.StatusCreated, created)
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[2]ss/{id} [get]
func (h Handler) Get(c *gin.Context) {
	got := result.FlatMap(parseID(c), func(id string) result.Result[%[3]s] {
		item, err := h.service.Get(c.Request.Context(), id)
		if err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(*item)
	})
	respond(c, http.StatusOK, got)
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[2]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[2]ss/{id} [patch]
func (h Handler) Update(c *gin.Context) {
	updated := result.FlatMap(parseID(c), func(id string) result.Result[%[3]s] {
		var updates map[string]any
		if err := c.ShouldBindJSON(&updates); err != nil {
			return result.Err[%[3]s](result.BadRequest(err.Error()))
		}
		if len(updates) == 0 {
			return result.Err[%[3]s](result.BadRequest("no fields to update"))
		}
		item, err := h.service.Update(c.Request.Context(), id, updates)
		if err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(*item)
	})
	respond(c, http.StatusOK, updated)
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[2]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[2]ss/{id} [delete]
func (h Handler) Delete(c *gin.Context) {
	id, err := parseID(c).Unwrap()
	if err != nil {
		respondError(c, err)
		return
	}
	if err := h.service.Delete(c.Request.Context(), id); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, api.APIMessage{Success: true, Message: "deleted"})
}

func parse%[3]sBody(c *gin.Context) result.Result[%[4]s] {
	var req %[4]s
	if err := c.ShouldBindJSON(&req); err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	if err := validator.Struct(req); err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	return result.Ok(req)
}

func parseID(c *gin.Context) result.Result[string] {
	id := c.Param("id")
	if id == "" {
		return result.Err[string](result.BadRequest("id is required"))
	}
	return result.Ok(id)
}

func respond[T any](c *gin.Context, status int, r result.Result[T]) {
	v, err := r.Unwrap()
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(status, api.APIResponse[T]{Success: true, Result: v})
}

func respondError(c *gin.Context, err error) {
	var he result.HTTPError
	switch {
	case errors.As(err, &he):
		fail(c, he.Status, he.Message)
	case errors.Is(err, ErrNotFound):
		fail(c, http.StatusNotFound, "not found")
	default:
		logrus.WithError(err).Error("%[2]s request failed")
		fail(c, http.StatusInternalServerError, "internal server error")
	}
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
`, module, domain, typeName, requestTypeName(typeName), assign)
}
