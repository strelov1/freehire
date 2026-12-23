# apploi: a healthcare hiring platform

This project does not crawl apploi. Its catalogue is healthcare work with almost no IT postings, so
the adapter was removed.

## Why this is out of scope

- **Yield, the reason.** Measured on 2026-09-18: roughly 100,000 open postings, every one of them
  healthcare. Of 9,529 titles sampled across the whole offset range, `classify.IsTech` accepted 2,
  and reading them by hand found no IT job (nursing homes, ABA therapy, caregivers, dietary cooks).
  61% still resolve a category, and a resolved category alone admits a posting to the index
  (`search.CategoryUnresolved`), so a working adapter would add about 60,000 nursing postings and no
  engineering ones.
- **Attribution, which is fixable.** `?employer=<id>` stopped scoping a board: on 2026-09-15 a real
  id, a nonsense id and no parameter at all returned byte-identical pages, the whole catalogue. Each
  of 5,833 boards stored it under its own company, 1,565,701 rows for 3,024 real postings. Every
  posting states its own `brand_name`, so a boardless adapter would attribute them correctly.

Revisit if a new measurement finds IT postings there. Measure the yield before writing code.

## Prior requests

- #3023: the removal. The deleted adapter is in git history.
