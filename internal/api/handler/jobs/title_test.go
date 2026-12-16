package jobs

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/api/apigen"
)

func TestReadTitleReadsSpecializationAndLevel(t *testing.T) {
	cases := []struct{ q, category, seniority string }{
		{"Senior Product Manager", "product", "senior"},
		{"Technical Product Manager", "product", ""},
		{"Senior Backend Engineer", "backend", "senior"},
		{"  Senior SOC Analyst  ", "security", "senior"},
		{"", "", ""},
		{"Wizard", "", ""},
	}
	for _, tc := range cases {
		out, err := NewTitleHandlers().ReadTitle(context.Background(), apigen.ReadTitleParams{Q: apigen.NewOptString(tc.q)})
		if err != nil {
			t.Fatalf("ReadTitle(%q): %v", tc.q, err)
		}
		if got := out.Data.Category.Value; got != tc.category {
			t.Errorf("ReadTitle(%q).category = %q, want %q", tc.q, got, tc.category)
		}
		if got := out.Data.Seniority.Value; got != tc.seniority {
			t.Errorf("ReadTitle(%q).seniority = %q, want %q", tc.q, got, tc.seniority)
		}
		if out.Data.Category.Set != (tc.category != "") {
			t.Errorf("ReadTitle(%q).category set = %v: an unnamed specialization is absent, not empty", tc.q, out.Data.Category.Set)
		}
	}
}

func TestReadTitleRefusesALongQuery(t *testing.T) {
	_, err := NewTitleHandlers().ReadTitle(context.Background(), apigen.ReadTitleParams{
		Q: apigen.NewOptString(strings.Repeat("a", titleMaxRunes+1)),
	})
	var fe *fiber.Error
	if !errors.As(err, &fe) || fe.Code != fiber.StatusBadRequest {
		t.Fatalf("err = %v, want a 400", err)
	}
}

func TestRegisterMountsTitleReading(t *testing.T) {
	app := fiber.New()
	NewTitleHandlers().Register(app.Group("/api/v1"), func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusTeapot) })
	resp, err := app.Test(httptest.NewRequestWithContext(context.Background(), fiber.MethodGet, "/api/v1/dictionary/title", nil))
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != fiber.StatusTeapot {
		t.Errorf("status = %d, want the contract handler's %d", resp.StatusCode, fiber.StatusTeapot)
	}
}
