package swagger

import "os"

// SpecPath is where `make docs` (swag init) writes the OpenAPI document.
const SpecPath = "docs/swagger.json"

// Spec returns the generated OpenAPI document, or a minimal placeholder when it
// has not been generated yet. Run `make docs` to produce the full spec.
func Spec() []byte {
	if b, err := os.ReadFile(SpecPath); err == nil {
		return b
	}
	return []byte(placeholder)
}

const placeholder = `{"swagger":"2.0","info":{"title":"API","version":"1.0.0"},"paths":{}}`

// Page renders Swagger UI, pointed at /swagger/doc.json.
const Page = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8"/>
  <meta name="viewport" content="width=device-width, initial-scale=1"/>
  <title>API Docs</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css"/>
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = function () {
      window.ui = SwaggerUIBundle({ url: "/swagger/doc.json", dom_id: "#swagger-ui" });
    };
  </script>
</body>
</html>`
