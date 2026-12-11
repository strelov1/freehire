package handler

import (
	"context"
	"errors"
	"log"

	"github.com/gofiber/fiber/v2"

	"github.com/strelov1/freehire/internal/api/apigen"
	"github.com/strelov1/freehire/internal/identity/accounts"
)

// Passwordless sign-in by a mailed code. Both routes answer the same for a registered and
// an unregistered address: request always mails the same code, and verify signs into the
// address's account or creates one, so neither is an enumeration oracle.

// signInCodeError maps the sign-in code sentinels to HTTP errors; the rest go through
// recoveryError, which already words the shared code errors.
func signInCodeError(err error) error {
	switch {
	case errors.Is(err, accounts.ErrInvalidEmail):
		return fiber.NewError(fiber.StatusBadRequest, "enter a valid email address")
	case errors.Is(err, accounts.ErrTooManyCodes):
		// Coded: the form must tell it from the cooldown, which promises a usable code.
		return authError(fiber.StatusTooManyRequests, "too_many_codes", "too many codes sent to this address — try again in an hour")
	case errors.Is(err, accounts.ErrAccountSuspended):
		return errAccountSuspended
	default:
		return recoveryError(err)
	}
}

// RequestSignInCode mails a six-digit sign-in code to the address. 202 for any valid
// address; 429 inside the per-address cooldown or over its hourly cap. A deployment with
// no mail transport also answers 202 and logs it, like forgot-password: it is a
// configuration fault, not something the caller can act on.
func (h *authHandlers) RequestSignInCode(ctx context.Context, req *apigen.AuthSignInCodeRequest) error {
	err := h.accounts.RequestSignInCode(ctx, req.Email.Value)
	if errors.Is(err, accounts.ErrMailUnavailable) {
		log.Printf("auth: sign-in code for %q not sent: %v", maskEmail(req.Email.Value), err)
		return nil
	}
	if err != nil {
		return signInCodeError(err)
	}
	return nil
}

type signInCodeRequest struct {
	Email string `json:"email"`
	Code  string `json:"code"`
	// Timezone is the browser-detected IANA zone, used only when the code creates the account.
	Timezone *string `json:"timezone"`
}

// SignInWithCode spends a mailed code, starts a session and returns the user: 201 when
// the code created the account, 200 when it signed into an existing one.
func (h *authHandlers) SignInWithCode(c *fiber.Ctx) error {
	var in signInCodeRequest
	if err := c.BodyParser(&in); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "invalid request body")
	}
	user, created, err := h.accounts.SignInWithCode(c.Context(), in.Email, in.Code, in.Timezone)
	if err != nil {
		return signInCodeError(err)
	}
	if err := h.setSession(c, user.ID); err != nil {
		return err
	}
	// After the session, never before; a no-op for an account that existed already.
	h.attributeInvite(c, user.ID)
	status := fiber.StatusOK
	if created {
		status = fiber.StatusCreated
	}
	return c.Status(status).JSON(fiber.Map{"data": h.toUserResponseWithTier(c.Context(), user)})
}

// RequestReauthCode mails a sign-in code to the caller's OWN address, so an account with no
// password and no provider (one a code created) can still prove it is them before a gated
// action. Cookie-only: the address comes from the session, never from the body. The same
// per-address cooldown and hourly cap as signing in apply.
func (h *authHandlers) RequestReauthCode(c *fiber.Ctx) error {
	uid, err := requireUserID(c)
	if err != nil {
		return err
	}
	user, err := h.accounts.UserByID(c.Context(), uid)
	if err != nil {
		return accountsError(err)
	}
	if err := h.accounts.RequestSignInCode(c.Context(), user.Email); err != nil {
		return signInCodeError(err)
	}
	return c.SendStatus(fiber.StatusAccepted)
}

// ReauthWithCode spends a code mailed to the caller's own address and issues a recent-auth
// proof for this session, the code twin of PasswordReauthV2.
func (h *authHandlers) ReauthWithCode(c *fiber.Ctx) error {
	uid, err := requireUserID(c)
	if err != nil {
		return err
	}
	var in verifyCodeRequest
	if err := c.BodyParser(&in); err != nil {
		return authError(fiber.StatusBadRequest, "invalid_request", "invalid request body")
	}
	user, err := h.accounts.UserByID(c.Context(), uid)
	if err != nil {
		return accountsError(err)
	}
	if err := h.accounts.ConfirmSignInCode(c.Context(), user.Email, in.Code); err != nil {
		return signInCodeError(err)
	}
	version, err := h.queries.GetUserTokenVersion(c.Context(), uid)
	if err != nil {
		return err
	}
	sessionHash, err := h.currentSessionHashOrRotate(c, uid, version)
	if err != nil {
		return err
	}
	return h.issueRecent(c, uid, version, sessionHash)
}
