// Package mailmeta names product-generated mail so inbound readers can avoid notification loops.
package mailmeta

const NotificationHeader = "X-Freehire-Notification"
const InboxDigest = "inbox-digest"

const ApplicationDigest = "application-digest"

// IsOwnNotification reports mail this product generated: a non-empty kind under the
// NotificationHeader marker beside Auto-Submitted: auto-generated. The kind is not
// enumerated — every notification mail sets both (emailnotify.Message.headers), so
// a new kind needs no registration here — and both are required so unrelated
// automated mail, or a message that merely quotes the marker, stays visible.
func IsOwnNotification(kind, submitted string) bool {
	return kind != "" && submitted == "auto-generated"
}
