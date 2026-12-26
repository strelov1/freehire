package handler

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/ingest/employer"
	"github.com/strelov1/freehire/internal/ingest/moderation"
)

// A queue row is apigen.EmployerAccount plus two queue-only fields. The wire struct does not
// embed the account, so employerPendingClaimOut copies every account field by name, and a
// field ogen later adds to EmployerAccount would be dropped there silently — Go has no
// "every field assigned" check for struct literals. So walk the type instead: each
// EmployerAccount field must exist on EmployerPendingClaim and carry the account's value.
func TestEmployerPendingClaimOut_CarriesEveryAccountField(t *testing.T) {
	verifiedAt := time.Date(2026, 11, 6, 12, 0, 0, 0, time.UTC)
	confirmedAt := verifiedAt.Add(time.Minute)
	claim := employer.PendingClaim{PendingAccount: employer.PendingAccount{
		Account: employer.Account{
			UserID:           42,
			CompanySlug:      "acme",
			CompanyName:      "Acme",
			WorkEmail:        "hr@acme.test",
			Member:           true,
			Status:           employer.StatusPending,
			VerifiedAt:       &verifiedAt,
			EmailConfirmedAt: &confirmedAt,
			CreatedAt:        verifiedAt,
		},
		Website: "https://acme.test",
	}}

	want := employerAccountOut(claim.Account)
	got := employerPendingClaimOut(claim)

	accountType, rowType := reflect.TypeOf(want), reflect.TypeOf(got)
	accountValue, rowValue := reflect.ValueOf(want), reflect.ValueOf(got)
	for i := 0; i < accountType.NumField(); i++ {
		field := accountType.Field(i)
		rowField, ok := rowType.FieldByName(field.Name)
		if !ok || rowField.Type != field.Type {
			t.Fatalf("apigen.EmployerPendingClaim has no field %s %s: add it to the wire shape, then to employerPendingClaimOut", field.Name, field.Type)
		}
		gotField := rowValue.FieldByName(field.Name)
		// The fixture gives every account field a non-zero value, so a zero here is a field
		// the mapping stopped copying — the loss that motivates this test.
		if gotField.IsZero() {
			t.Errorf("%s is zero on the claim row: employerPendingClaimOut no longer copies it from the account", field.Name)
			continue
		}
		if got, want := gotField.Interface(), accountValue.Field(i).Interface(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, want the account's %+v", field.Name, got, want)
		}
	}
	if got.Website != claim.Website {
		t.Errorf("Website = %q, want %q", got.Website, claim.Website)
	}
}

// A new vacancy is checked by the moderation package that mints it, so its refusal reaches the employer's
// handler under that package's ErrInvalid.
func TestEmployerError_AnInvalidVacancyIsABadRequestWithTheReason(t *testing.T) {
	refused := moderation.CreateInput{Title: "Engineer", Company: "Acme", URL: "/jobs/1"}.Validate()
	var got *fiber.Error
	if !errors.As(employerError(refused), &got) || got.Code != fiber.StatusBadRequest || got.Message != refused.Error() {
		t.Errorf("employerError(%v) = %v, want a 400 with that text", refused, got)
	}
}

// Every ReviewReason the domain declares must map to its own wire value. A switch on a
// string type compiles without a case for a new constant, which then falls to the default
// and reaches a client as "manual_review" — a reason the moderator queue has a message for,
// so nothing downstream would notice. The constants are read from review.go's source rather
// than listed here: a hand-written list would simply omit the new constant too, and a
// review.go that declares none fails the test instead of passing vacuously.
func TestEmployerReviewReasonOut_MapsEveryConstant(t *testing.T) {
	for _, c := range reviewReasonConstants(t) {
		got := employerReviewReasonOut(employer.ReviewReason(c.value))
		if got == apigen.EmployerClaimReviewReasonManualReview && c.name != "ReviewManual" {
			t.Errorf("%s (%q) has no case in employerReviewReasonOut: it falls to the default and is sent as manual_review", c.name, c.value)
		}
		if string(got) != c.value {
			t.Errorf("%s maps to %q, want the same value on the wire", c.name, got)
		}
	}
	if got := employerReviewReasonOut("not-a-reason"); got != apigen.EmployerClaimReviewReasonManualReview {
		t.Errorf("unmapped reason = %q, want manual_review", got)
	}
}

// reviewReasonConstants reads every `Name ReviewReason = "value"` in review.go.
type reviewReasonConstant struct{ name, value string }

func reviewReasonConstants(t *testing.T) []reviewReasonConstant {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "../../ingest/employer/review.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var out []reviewReasonConstant
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Names) != 1 || spec.Type == nil {
			return true
		}
		if id, ok := spec.Type.(*ast.Ident); !ok || id.Name != "ReviewReason" {
			return true
		}
		lit, ok := spec.Values[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		value, _ := strconv.Unquote(lit.Value)
		out = append(out, reviewReasonConstant{spec.Names[0].Name, value})
		return true
	})
	if len(out) == 0 {
		t.Fatal("found no ReviewReason constants in review.go: the parser drifted and would pass vacuously")
	}
	return out
}
