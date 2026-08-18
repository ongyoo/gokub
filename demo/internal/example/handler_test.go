package example

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	SetRoutes(router.Group("/examples"), NewHandler(NewService(newMemRepository(), nil)))
	return router
}

func TestHandlerEndpoints(t *testing.T) {
	router := newTestRouter()

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/examples", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/examples", strings.NewReader(`{"name":"example","price":1.5}`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: got %d body=%s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	bad := httptest.NewRequest(http.MethodPost, "/examples", strings.NewReader("{}"))
	bad.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, bad)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("create invalid: got %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/examples/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get missing: got %d", rec.Code)
	}
}
