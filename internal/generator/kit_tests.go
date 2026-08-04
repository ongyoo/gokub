package generator

import "fmt"

// kitHandlerTestFile returns a handler integration test for the framework.
func kitHandlerTestFile(framework, pkg string, fields []Field) string {
	switch framework {
	case "fiber":
		return kitFiberHandlerTest(pkg, fields, "github.com/gofiber/fiber/v3")
	case "fiber-v2":
		return kitFiberHandlerTest(pkg, fields, "github.com/gofiber/fiber/v2")
	case "echo":
		return kitEchoHandlerTest(pkg, fields)
	default:
		return kitGinHandlerTest(pkg, fields)
	}
}

func kitGinHandlerTest(pkg string, fields []Field) string {
	invalid := ""
	if hasRequired(fields) {
		invalid = "\n\trec = httptest.NewRecorder()\n" +
			"\tbad := httptest.NewRequest(http.MethodPost, \"/" + pkg + "s\", strings.NewReader(\"{}\"))\n" +
			"\tbad.Header.Set(\"Content-Type\", \"application/json\")\n" +
			"\trouter.ServeHTTP(rec, bad)\n" +
			"\tif rec.Code != http.StatusBadRequest {\n\t\tt.Fatalf(\"create invalid: got %d\", rec.Code)\n\t}\n"
	}
	return fmt.Sprintf(`package %[1]s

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
	SetRoutes(router.Group("/%[1]ss"), NewHandler(NewService(newMemRepository(), nil)))
	return router
}

func TestHandlerEndpoints(t *testing.T) {
	router := newTestRouter()

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/%[1]ss", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: got %%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/%[1]ss", strings.NewReader(`+tick+`%[2]s`+tick+`))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: got %%d body=%%s", rec.Code, rec.Body.String())
	}
%[3]s
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/%[1]ss/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get missing: got %%d", rec.Code)
	}
}
`, pkg, sampleJSONBody(fields), invalid)
}

func kitEchoHandlerTest(pkg string, fields []Field) string {
	invalid := ""
	if hasRequired(fields) {
		invalid = "\n\trec = httptest.NewRecorder()\n" +
			"\tbad := httptest.NewRequest(http.MethodPost, \"/" + pkg + "s\", strings.NewReader(\"{}\"))\n" +
			"\tbad.Header.Set(\"Content-Type\", \"application/json\")\n" +
			"\te.ServeHTTP(rec, bad)\n" +
			"\tif rec.Code != http.StatusBadRequest {\n\t\tt.Fatalf(\"create invalid: got %d\", rec.Code)\n\t}\n"
	}
	return fmt.Sprintf(`package %[1]s

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"
)

func newTestServer() *echo.Echo {
	e := echo.New()
	SetRoutes(e.Group("/%[1]ss"), NewHandler(NewService(newMemRepository(), nil)))
	return e
}

func TestHandlerEndpoints(t *testing.T) {
	e := newTestServer()

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/%[1]ss", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list: got %%d", rec.Code)
	}

	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/%[1]ss", strings.NewReader(`+tick+`%[2]s`+tick+`))
	req.Header.Set("Content-Type", "application/json")
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: got %%d body=%%s", rec.Code, rec.Body.String())
	}
%[3]s
	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/%[1]ss/missing", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get missing: got %%d", rec.Code)
	}
}
`, pkg, sampleJSONBody(fields), invalid)
}

func kitFiberHandlerTest(pkg string, fields []Field, importPath string) string {
	invalid := ""
	if hasRequired(fields) {
		invalid = "\n\tbadReq := httptest.NewRequest(http.MethodPost, \"/" + pkg + "s\", strings.NewReader(\"{}\"))\n" +
			"\tbadReq.Header.Set(\"Content-Type\", \"application/json\")\n" +
			"\tresp, err = app.Test(badReq)\n" +
			"\tif err != nil {\n\t\tt.Fatal(err)\n\t}\n" +
			"\tif resp.StatusCode != http.StatusBadRequest {\n\t\tt.Fatalf(\"create invalid: got %d\", resp.StatusCode)\n\t}\n"
	}
	return fmt.Sprintf(`package %[1]s

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"%[4]s"
)

func newTestApp() *fiber.App {
	app := fiber.New()
	SetRoutes(app.Group("/%[1]ss"), NewHandler(NewService(newMemRepository(), nil)))
	return app
}

func TestHandlerEndpoints(t *testing.T) {
	app := newTestApp()

	resp, err := app.Test(httptest.NewRequest(http.MethodGet, "/%[1]ss", nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list: got %%d", resp.StatusCode)
	}

	req := httptest.NewRequest(http.MethodPost, "/%[1]ss", strings.NewReader(`+tick+`%[2]s`+tick+`))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create: got %%d", resp.StatusCode)
	}
%[3]s
	resp, err = app.Test(httptest.NewRequest(http.MethodGet, "/%[1]ss/missing", nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("get missing: got %%d", resp.StatusCode)
	}
}
`, pkg, sampleJSONBody(fields), invalid, importPath)
}
