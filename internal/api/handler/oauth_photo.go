package handler

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/strelov1/freehire/internal/candidate/headshot"
	"github.com/strelov1/freehire/internal/platform/safehttp"
)

// providerPhotoTimeout bounds the whole adoption, the download and the store. It holds up the
// sign-in redirect, so it is short: LinkedIn's CDN answers in well under a second.
const providerPhotoTimeout = 5 * time.Second

// maxProviderPhotoBytes caps the download; LinkedIn's largest profile photo is well under it.
const maxProviderPhotoBytes = 5 << 20

// photoAdopter stores a provider's photo as the account's headshot (headshot.Store).
type photoAdopter interface {
	Status(ctx context.Context, userID int64) (headshot.Meta, error)
	Put(ctx context.Context, userID int64, data []byte) (headshot.Meta, error)
}

// providerPhotoClient fetches the photo through the SSRF guard: the URL comes from the
// provider's answer, not from us.
var providerPhotoClient = safehttp.NewClient(providerPhotoTimeout)

// adoptProviderPhoto takes the provider's photo as the headshot of an account that has none,
// so a sign-in never replaces a photo the member chose. It runs before the redirect, while no
// page of the account is open yet: a background write could land after the member uploads
// their own photo or deletes the account. It only logs: a missing photo never fails a sign-in.
func (h *authHandlers) adoptProviderPhoto(ctx context.Context, userID int64, pictureURL string) {
	if h.photos == nil || pictureURL == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, providerPhotoTimeout)
	defer cancel()
	if err := adoptPhoto(ctx, h.photos, providerPhotoClient, userID, pictureURL); err != nil {
		log.Printf("oauth: provider photo for user %d: %v", userID, err)
	}
}

func adoptPhoto(ctx context.Context, photos photoAdopter, client *http.Client, userID int64, pictureURL string) error {
	meta, err := photos.Status(ctx, userID)
	if err != nil || meta.Present {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pictureURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxProviderPhotoBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxProviderPhotoBytes {
		return fmt.Errorf("photo is over %d bytes", maxProviderPhotoBytes)
	}
	_, err = photos.Put(ctx, userID, data)
	return err
}
