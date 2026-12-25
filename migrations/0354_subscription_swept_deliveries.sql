-- Per subscription, the newest notified_at among its subscription_matches rows that the
-- ledger sweep deleted, so "last delivered" survives the sweep.
--
-- ListSubscriptionDeliveryStats reads a subscription's last delivery from its newest notified
-- row. cmd/sweep-subscription-matches deletes the rows of postings that left the listing, so
-- every row a subscription was sent can be gone. The sweep writes this table in the same
-- statement as the delete (SweepUnlistedJobMatches), so no delivery time is lost: not one
-- from before this table existed, and not one whose send failed to record anything else.
--
-- Written only by the sweep, one run at a time. No foreign key to subscriptions: a cascade
-- from deleting an alert or an account would lock this row while the sweep, holding that
-- subscription's ledger rows, waits to write it, and the two could deadlock. The sweep
-- removes the row of a deleted subscription on its next run instead
-- (DeleteOrphanSweptDeliveries).
CREATE TABLE subscription_swept_deliveries (
    subscription_id  bigint PRIMARY KEY,
    last_notified_at timestamptz NOT NULL
);
