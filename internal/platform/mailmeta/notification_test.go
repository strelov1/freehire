package mailmeta

import "testing"

// The kind is not enumerated: any non-empty one beside auto-generated is our own
// mail, so a new notification kind needs no registration here.
func TestOwnNotificationsAreRecognized(t *testing.T) {
	for _, kind := range []string{InboxDigest, ApplicationDigest, "buddy-invitation", "some-future-kind"} {
		if !IsOwnNotification(kind, "auto-generated") {
			t.Errorf("kind %q not recognized", kind)
		}
	}
}

// Both headers are required, so unrelated automated mail and a message that
// merely quotes the marker stay visible to the reader.
func TestForeignMailIsNotRecognized(t *testing.T) {
	for _, tc := range []struct{ name, kind, submitted string }{
		{"no marker", "", "auto-generated"},
		{"marker without auto-submitted", InboxDigest, "no"},
		{"marker with other auto-submitted", InboxDigest, "auto-replied"},
		{"auto-submitted without marker", "", "auto-generated"},
	} {
		if IsOwnNotification(tc.kind, tc.submitted) {
			t.Errorf("%s: kind=%q submitted=%q marked as own notification", tc.name, tc.kind, tc.submitted)
		}
	}
}
