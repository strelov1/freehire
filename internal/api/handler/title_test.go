package handler

import (
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/api/handler/jobs"
)

func TestReadTitleEndpoint(t *testing.T) {
	h := jobs.NewTitleHandlers()
	app := fiber.New(fiber.Config{ErrorHandler: RenderError})
	h.Register(app.Group("/api/v1"), newContract(contractHandlers{TitleHandlers: h}))

	status, body := doGet(t, app, "/api/v1/dictionary/title?q=Senior%20Product%20Manager")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	data, _ := body["data"].(map[string]any)
	if data["category"] != "product" || data["seniority"] != "senior" {
		t.Errorf("data = %v, want product at senior", data)
	}

	status, body = doGet(t, app, "/api/v1/dictionary/title?q=Wizard")
	if status != fiber.StatusOK {
		t.Fatalf("status = %d, want 200", status)
	}
	data, _ = body["data"].(map[string]any)
	if _, ok := data["category"]; ok {
		t.Errorf("data = %v: a title naming no specialization carries no category field", data)
	}
}
