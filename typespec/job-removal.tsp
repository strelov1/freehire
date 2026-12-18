import "@typespec/http";
import "@typespec/openapi";

using Http;
using TypeSpec.OpenAPI;

namespace Freehire;

// Paid removal of one job posting (the /job-removal page). Public: the payer is usually an
// employer with no account. The posting is hidden once Stripe reports the payment, through the
// billing webhook; this route only opens the checkout.

model JobRemovalRequest {
  /** The posting's freehire URL (`https://freehire.me/jobs/<slug>`) or its slug. */
  job: string;
}

model JobRemovalCheckout {
  /** Stripe Checkout page to send the browser to. */
  url: string;

  /** The posting it removes, so the page can name it. */
  job_slug: string;
  job_title: string;
  job_company: string;

  /** What the removal costs, in USD cents. */
  price_cents: int64;
}

model JobRemovalCheckoutHeaders {
  @header("Cache-Control") cacheControl: string;
  @body response: Data<JobRemovalCheckout>;
}

/**
 * Returns a Stripe Checkout URL that pays for removing one job posting. Once paid, the posting
 * answers 404 and leaves search for good. 404 for a reference that names no listed public
 * posting, or when payments are not configured; 429 past ten tries a minute from one address.
 */
@summary("Start a paid job posting removal.")
@useAuth(NoAuth)
@opExample(#{
  parameters: #{
    body: #{
      job: "https://freehire.me/jobs/senior-go-engineer-acme-bwbio6jg",
    },
  },
})
@tag("Job removal")
@route("/job-removals")
@post
op createJobRemoval(@body body: JobRemovalRequest): JobRemovalCheckoutHeaders | Problem;
