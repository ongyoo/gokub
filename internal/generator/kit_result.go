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

// resultFW carries the framework-specific fragments the result handler needs.
type resultFW struct {
	ctxType  string
	reqCtx   string
	param    string
	query    string
	bindReq  string
	bindUpd  string
	fwImport string
	// json returns a c.JSON write for the framework: c.Status(s).JSON(p) for
	// Fiber, c.JSON(s, p) for Echo/Gin.
	json func(status, payload string) string
}

func resultFramework(framework string) resultFW {
	fiberJSON := func(status, payload string) string { return "c.Status(" + status + ").JSON(" + payload + ")" }
	stdJSON := func(status, payload string) string { return "c.JSON(" + status + ", " + payload + ")" }
	switch framework {
	case "fiber":
		return resultFW{"fiber.Ctx", "c.Context()", `c.Params("id")`, "c.Query", "c.Bind().Body(&req)", "c.Bind().Body(&updates)", "github.com/gofiber/fiber/v3", fiberJSON}
	case "fiber-v2":
		return resultFW{"*fiber.Ctx", "c.Context()", `c.Params("id")`, "c.Query", "c.BodyParser(&req)", "c.BodyParser(&updates)", "github.com/gofiber/fiber/v2", fiberJSON}
	case "echo":
		return resultFW{"echo.Context", "c.Request().Context()", `c.Param("id")`, "c.QueryParam", "c.Bind(&req)", "c.Bind(&updates)", "github.com/labstack/echo/v4", stdJSON}
	default:
		return resultFW{"*gin.Context", "c.Request.Context()", `c.Param("id")`, "c.Query", "c.ShouldBindJSON(&req)", "c.ShouldBindJSON(&updates)", "github.com/gin-gonic/gin", stdJSON}
	}
}

// kitResultHandler returns a Result/railway-style handler: each public method is
// a flat composition (parse then a named business step) finished by respond, so
// the body binding and error branches live in small named steps, not the
// handler. Gin's handlers return nothing, so it has its own writer.
func kitResultHandler(module, framework, domain, typeName, assign string) string {
	t := resultFramework(framework)
	req := requestTypeName(typeName)
	if framework == "gin" {
		return kitResultHandlerGin(module, domain, typeName, req, assign, t)
	}

	listPayload := fmt.Sprintf(`api.PaginatedContent[[]%[1]s]{
		APIResponse: api.APIResponse[[]%[1]s]{Success: true, Result: nonNil(items)},
		Total:       total,
		Page:        int64(q.Page),
		PerPage:     int64(q.PageSize),
		TotalPage:   totalPages(total, q.PageSize),
	}`, typeName)

	return fmt.Sprintf(`package %[1]s

import (
	"context"
	"errors"
	"net/http"

	"%[12]s"
	"github.com/sirupsen/logrus"

	"%[2]s/pkg/api"
	"%[2]s/pkg/result"
	"%[2]s/pkg/utils"
	"%[2]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints in the Result (railway) style.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler { return Handler{service: service} }

// List godoc
// @Summary  List %[3]s records
// @Tags     %[1]s
// @Produce  json
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[1]ss [get]
func (h Handler) List(c %[5]s) error {
	q := Query{Page: utils.Atoi(%[7]s("page"), 1), PageSize: utils.Atoi(%[7]s("pageSize"), 20), Search: %[7]s("search")}
	items, total, err := h.service.List(%[6]s, q)
	if err != nil {
		return respondError(c, err)
	}
	return %[13]s
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[1]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[1]ss [post]
func (h Handler) Create(c %[5]s) error {
	return respond(c, http.StatusCreated, result.FlatMap(parse%[3]sBody(c), h.create(%[6]s)))
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[1]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[1]ss/{id} [get]
func (h Handler) Get(c %[5]s) error {
	return respond(c, http.StatusOK, result.FlatMap(parseID(c), h.get(%[6]s)))
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[1]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[1]ss/{id} [patch]
func (h Handler) Update(c %[5]s) error {
	return respond(c, http.StatusOK, result.FlatMap(parseID(c), h.update(c)))
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[1]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[1]ss/{id} [delete]
func (h Handler) Delete(c %[5]s) error {
	id, err := parseID(c).Unwrap()
	if err != nil {
		return respondError(c, err)
	}
	if err := h.service.Delete(%[6]s, id); err != nil {
		return respondError(c, err)
	}
	return %[14]s
}

// --- business steps (isolated so the handlers stay flat compositions) ---

func (h Handler) create(ctx context.Context) func(%[4]s) result.Result[%[3]s] {
	return func(req %[4]s) result.Result[%[3]s] {
		item := %[3]s{%[11]s}
		if err := h.service.Create(ctx, &item); err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(item)
	}
}

func (h Handler) get(ctx context.Context) func(string) result.Result[%[3]s] {
	return func(id string) result.Result[%[3]s] {
		return result.Map(result.Lift(h.service.Get(ctx, id)), deref%[3]s)
	}
}

func (h Handler) update(c %[5]s) func(string) result.Result[%[3]s] {
	return func(id string) result.Result[%[3]s] {
		var updates map[string]any
		if err := %[10]s; err != nil {
			return result.Err[%[3]s](result.BadRequest(err.Error()))
		}
		if len(updates) == 0 {
			return result.Err[%[3]s](result.BadRequest("no fields to update"))
		}
		return result.Map(result.Lift(h.service.Update(%[6]s, id, updates)), deref%[3]s)
	}
}

func deref%[3]s(item *%[3]s) %[3]s { return *item }

// --- parsing and response helpers ---

func parse%[3]sBody(c %[5]s) result.Result[%[4]s] {
	var req %[4]s
	if err := %[9]s; err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	if err := validator.Struct(req); err != nil {
		return result.Err[%[4]s](result.BadRequest(err.Error()))
	}
	return result.Ok(req)
}

func parseID(c %[5]s) result.Result[string] {
	id := %[8]s
	if id == "" {
		return result.Err[string](result.BadRequest("id is required"))
	}
	return result.Ok(id)
}

// respond writes a success value in the API envelope, or funnels the error
// through respondError.
func respond[T any](c %[5]s, status int, r result.Result[T]) error {
	v, err := r.Unwrap()
	if err != nil {
		return respondError(c, err)
	}
	return %[15]s
}

// respondError maps an error to a response: an explicit HTTPError keeps its
// status, the not-found sentinel becomes 404, anything else is a logged generic
// 500 that never leaks internals to the client.
func respondError(c %[5]s, err error) error {
	var he result.HTTPError
	switch {
	case errors.As(err, &he):
		return fail(c, he.Status, he.Message)
	case errors.Is(err, ErrNotFound):
		return fail(c, http.StatusNotFound, "not found")
	default:
		logrus.WithError(err).Error("%[1]s request failed")
		return fail(c, http.StatusInternalServerError, "internal server error")
	}
}

func fail(c %[5]s, status int, message string) error {
	return %[16]s
}

func totalPages(total int64, pageSize int) int64 {
	if pageSize <= 0 {
		return 0
	}
	return (total + int64(pageSize) - 1) / int64(pageSize)
}

// nonNil turns a nil slice into an empty one. encoding/json writes a nil slice
// as null, and clients that expect an array break on an empty list (a blank
// screen instead of "no results"). Every list response passes through here.
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
`,
		domain, module, typeName, req, t.ctxType, t.reqCtx, t.query, t.param, t.bindReq, t.bindUpd, assign, t.fwImport,
		t.json("http.StatusOK", listPayload),
		t.json("http.StatusOK", "api.APIMessage{Success: true, Message: \"deleted\"}"),
		t.json("status", "api.APIResponse[T]{Success: true, Result: v}"),
		t.json("status", "api.APIError{ErrorCode: http.StatusText(status), Message: message}"),
	)
}

// kitResultHandlerGin renders the Gin variant, whose handlers return nothing.
func kitResultHandlerGin(module, domain, typeName, req, assign string, t resultFW) string {
	listPayload := fmt.Sprintf(`api.PaginatedContent[[]%[1]s]{
		APIResponse: api.APIResponse[[]%[1]s]{Success: true, Result: nonNil(items)},
		Total:       total,
		Page:        int64(q.Page),
		PerPage:     int64(q.PageSize),
		TotalPage:   totalPages(total, q.PageSize),
	}`, typeName)

	return fmt.Sprintf(`package %[1]s

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"

	"%[2]s/pkg/api"
	"%[2]s/pkg/result"
	"%[2]s/pkg/utils"
	"%[2]s/pkg/validator"
)

// Handler exposes the %[3]s HTTP endpoints in the Result (railway) style.
type Handler struct {
	service Service
}

// NewHandler builds a Handler over the %[3]s service.
func NewHandler(service Service) Handler { return Handler{service: service} }

// List godoc
// @Summary  List %[3]s records
// @Tags     %[1]s
// @Produce  json
// @Success  200  {object}  api.PaginatedContent[[]%[3]s]
// @Router   /%[1]ss [get]
func (h Handler) List(c *gin.Context) {
	q := Query{Page: utils.Atoi(c.Query("page"), 1), PageSize: utils.Atoi(c.Query("pageSize"), 20), Search: c.Query("search")}
	items, total, err := h.service.List(c.Request.Context(), q)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, %[6]s)
}

// Create godoc
// @Summary  Create a %[3]s
// @Tags     %[1]s
// @Accept   json
// @Produce  json
// @Param    body  body  %[4]s  true  "payload"
// @Success  201  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[1]ss [post]
func (h Handler) Create(c *gin.Context) {
	respond(c, http.StatusCreated, result.FlatMap(parse%[3]sBody(c), h.create(c.Request.Context())))
}

// Get godoc
// @Summary  Get a %[3]s by id
// @Tags     %[1]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  404  {object}  api.APIError
// @Router   /%[1]ss/{id} [get]
func (h Handler) Get(c *gin.Context) {
	respond(c, http.StatusOK, result.FlatMap(parseID(c), h.get(c.Request.Context())))
}

// Update godoc
// @Summary  Update a %[3]s
// @Tags     %[1]s
// @Accept   json
// @Produce  json
// @Param    id    path  string          true  "identifier"
// @Param    body  body  map[string]any  true  "fields to update"
// @Success  200  {object}  api.APIResponse[%[3]s]
// @Failure  400  {object}  api.APIError
// @Router   /%[1]ss/{id} [patch]
func (h Handler) Update(c *gin.Context) {
	respond(c, http.StatusOK, result.FlatMap(parseID(c), h.update(c)))
}

// Delete godoc
// @Summary  Delete a %[3]s
// @Tags     %[1]s
// @Produce  json
// @Param    id   path  string  true  "identifier"
// @Success  200  {object}  api.APIMessage
// @Router   /%[1]ss/{id} [delete]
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

// --- business steps (isolated so the handlers stay flat compositions) ---

func (h Handler) create(ctx context.Context) func(%[4]s) result.Result[%[3]s] {
	return func(req %[4]s) result.Result[%[3]s] {
		item := %[3]s{%[5]s}
		if err := h.service.Create(ctx, &item); err != nil {
			return result.Err[%[3]s](err)
		}
		return result.Ok(item)
	}
}

func (h Handler) get(ctx context.Context) func(string) result.Result[%[3]s] {
	return func(id string) result.Result[%[3]s] {
		return result.Map(result.Lift(h.service.Get(ctx, id)), deref%[3]s)
	}
}

func (h Handler) update(c *gin.Context) func(string) result.Result[%[3]s] {
	return func(id string) result.Result[%[3]s] {
		var updates map[string]any
		if err := c.ShouldBindJSON(&updates); err != nil {
			return result.Err[%[3]s](result.BadRequest(err.Error()))
		}
		if len(updates) == 0 {
			return result.Err[%[3]s](result.BadRequest("no fields to update"))
		}
		return result.Map(result.Lift(h.service.Update(c.Request.Context(), id, updates)), deref%[3]s)
	}
}

func deref%[3]s(item *%[3]s) %[3]s { return *item }

// --- parsing and response helpers ---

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
		logrus.WithError(err).Error("%[1]s request failed")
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

// nonNil turns a nil slice into an empty one. encoding/json writes a nil slice
// as null, and clients that expect an array break on an empty list (a blank
// screen instead of "no results"). Every list response passes through here.
func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
`, domain, module, typeName, req, assign, listPayload)
}
