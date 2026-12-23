import "@typespec/http";
import "@typespec/openapi";

using Http;
using TypeSpec.OpenAPI;

namespace Freehire;

// A candidate's booking link: one unguessable public page per application where a recruiter,
// with no account, books a 30-minute slot. The slots reuse the models buddies.tsp and
// mentorship.tsp declare. The public pair never names the candidate, their address or the
// application.

model BookingLinkEnableBody {
  /** The candidate's IANA zone, sent by the browser; the default hours are wall-clock times in it. */
  timezone: string;
}

model BookingLinkOut {
  /** The link's public page. The same URL on every call. */
  url: string;
}

model BookingLinkBookBody {
  /** RFC 3339; must be one of the offered slots. */
  starts_at: string;

  /** The booker's name, shown to the candidate; 1-200 characters, no control characters. */
  name: string;

  /** The booker's bare email address, shown to the candidate. */
  email: string;
}

model BookingLinkBooking {
  starts_at: utcDateTime;
  ends_at: utcDateTime;
}

model BookingLinkCancelBody {
  /** The manage token the confirmation email's cancellation link carries. */
  manage_token: string;
}

/** Turn on the caller's booking link for one of their applications. Pro or Ultra only (402). */
@summary("Turn on an application's booking link.")
@opExample(#{ parameters: #{ id: 42, body: #{ timezone: "Europe/Berlin" } } })
@tag("Booking links")
@route("/me/applications/{id}/booking-link")
@post
op enableBookingLink(@path id: int64, @body body: BookingLinkEnableBody): {
  @statusCode _: 201;
  @body body: Data<BookingLinkOut>;
} | Problem;

/** A link's free slots from now to its horizon, in the viewer's zone (UTC when unknown; `meta.timezone` says which). */
@useAuth(NoAuth)
@summary("List a booking link's free slots.")
@tag("Booking links")
@route("/booking/{token}/slots")
@get
op getBookingLinkSlots(@path token: string, @query tz?: string): MentorshipSlotsPage | Problem;

/** Book one of a link's slots. A taken or no longer offered slot is 409 `slot_unavailable`. */
@useAuth(NoAuth)
@summary("Book a slot through a booking link.")
@opExample(#{
  parameters: #{
    token: "<token>",
    body: #{ starts_at: "2026-12-01T09:00:00Z", name: "Jane Recruiter", email: "jane@example.com" },
  },
})
@tag("Booking links")
@route("/booking/{token}/bookings")
@post
op bookBookingLinkSlot(@path token: string, @body body: BookingLinkBookBody): {
  @statusCode _: 201;
  @body body: Data<BookingLinkBooking>;
} | Problem;

/** Cancel a meeting the caller booked through a link, by the interview it wrote. 404 when it is not theirs, already cancelled or begun. */
@summary("Cancel one of the caller's booking-link meetings.")
@tag("Booking links")
@opExample(#{
  parameters: #{
    interviewId: 42,
  },
})
@route("/me/booking-links/bookings/{interviewId}/cancel")
@post
op cancelBookingLinkInterview(@path interviewId: int64): {
  @statusCode _: 200;
  @body body: Data<BookingLinkBooking>;
} | Problem;

/** A recruiter cancels from the link in their confirmation. 403 when the manage token is wrong; 404 when the link does not resolve, or the booking is not this link's, already cancelled or already begun. */
@useAuth(NoAuth)
@summary("Cancel a booking through its link, with the manage token from the confirmation.")
@tag("Booking links")
@opExample(#{
  parameters: #{
    token: "k3Jt8QxZ0mVbN7cR2wYhF5sL9pD4nG6aT1uEiAo",
    bookingId: 7,
    body: #{ manage_token: "q7Xf2LmN9pR4sT8vW1yZ3aB6cD0eG5hJ" },
  },
})
@route("/booking/{token}/bookings/{bookingId}/cancel")
@post
op cancelBookingLinkBooking(@path token: string, @path bookingId: int64, @body body: BookingLinkCancelBody): {
  @statusCode _: 200;
  @body body: Data<BookingLinkBooking>;
} | Problem;
