package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gofiber/fiber/v2"
	"github.com/strelov1/freehire/internal/platform/json"

	"github.com/strelov1/freehire/internal/identity/auth"
	"github.com/strelov1/freehire/internal/identity/userprofile"
)

func TestPutProfileTitles_SavesTheNormalizedListAndMapsErrors(t *testing.T) {
	repo := &fakeProfileRepo{getRet: userprofile.Profile{UserID: 1, Specializations: []string{"product"}}}
	app, token := profileApp(t, repo)
	put := func(body, tok string) (int, []byte) {
		t.Helper()
		r := httptest.NewRequestWithContext(context.Background(), fiber.MethodPut, "/api/v1/me/profile/titles", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if tok != "" {
			r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: tok, Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode})
		}
		resp, err := app.Test(r)
		if err != nil {
			t.Fatalf("Test: %v", err)
		}
		defer resp.Body.Close()
		payload, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return resp.StatusCode, payload
	}

	if status, _ := put(`{"titles":["Product Owner"]}`, ""); status != fiber.StatusUnauthorized {
		t.Errorf("anonymous PUT = %d, want 401", status)
	}

	status, body := put(`{"titles":[" Product  Owner ","product owner","\"Product Manager\""]}`, token)
	want := []string{"Product Owner", "Product Manager"}
	if status != fiber.StatusOK || !slices.Equal(repo.titles, want) {
		t.Fatalf("PUT status=%d stored=%v, want 200 and %v", status, repo.titles, want)
	}
	var got struct {
		Data profileResponse `json:"data"`
	}
	if err := json.Unmarshal(body, &got); err != nil || !slices.Equal(got.Data.Titles, want) || !slices.Equal(got.Data.Specializations, []string{"product"}) {
		t.Errorf("PUT body = %+v err=%v, want the saved profile with its titles", got.Data, err)
	}

	repo.titlesSet = false
	if status, _ := put(`{"titles":["A","B","C","D","E","F"]}`, token); status != fiber.StatusBadRequest || repo.titlesSet {
		t.Errorf("six titles = %d (stored: %v), want 400 and nothing stored", status, repo.titlesSet)
	}
	if status, _ := put(`{"titles":["`+strings.Repeat("x", 101)+`"]}`, token); status != fiber.StatusBadRequest {
		t.Errorf("over-long title = %d, want 400", status)
	}
	ya := strings.Repeat("я", 60)
	tooLong := `{"titles":["1 ` + ya + `","2 ` + ya + `","3 ` + ya + `"]}`
	if status, body := put(tooLong, token); status != fiber.StatusBadRequest || !strings.Contains(string(body), "too long together") {
		t.Errorf("titles too long together = %d %s, want 400", status, body)
	}
	if status, _ := put(`{}`, token); status != fiber.StatusBadRequest {
		t.Errorf("missing titles = %d, want 400", status)
	}
	if status, _ := put(`{"titles":[]}`, token); status != fiber.StatusOK || repo.titles == nil || len(repo.titles) != 0 {
		t.Errorf("clearing = %d stored=%#v, want 200 and an empty list", status, repo.titles)
	}
}
