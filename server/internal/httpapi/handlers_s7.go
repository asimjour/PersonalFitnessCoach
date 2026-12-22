package httpapi

import (
	_ "embed"
	"net/http"
)

//go:embed openapi_embed.yaml
var embeddedOpenAPI []byte

// getOpenAPISpec publishes the complete OpenAPI 3.1 contract at GET /v1/openapi.yaml (Milestone S7).
func (h *handlers) getOpenAPISpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(embeddedOpenAPI)
}
