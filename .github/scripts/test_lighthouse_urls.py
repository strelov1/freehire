import unittest

from lighthouse_urls import pick


class PickTests(unittest.TestCase):
    def test_skips_closed_and_takes_the_first_open_job(self):
        data = [
            {
                "public_slug": "closed-ghost",
                "company_slug": "ghost",
                "closed_at": "2026-12-01",
            },
            {"public_slug": "open-role", "company_slug": "acme", "closed_at": None},
            {"public_slug": "older-role", "company_slug": "other"},
        ]
        self.assertEqual(pick(data), ("open-role", "acme"))

    def test_refuses_a_slug_that_cannot_go_in_a_url(self):
        for slug in (None, "", "Drop Table", "../admin", "a/b", "role\n"):
            with self.subTest(slug=slug):
                self.assertIsNone(pick([{"public_slug": slug, "company_slug": "acme"}]))
        self.assertIsNone(pick([{"public_slug": "role", "company_slug": None}]))

    def test_nothing_open(self):
        self.assertIsNone(pick([]))
        self.assertIsNone(
            pick([{"public_slug": "role", "company_slug": "acme", "closed_at": "x"}])
        )


if __name__ == "__main__":
    unittest.main()
