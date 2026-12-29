# Decisions

What we chose where the sources leave it open, or where the choice shapes the product. Newest last.

| # | Date | Item | Decision | Why |
|---|---|---|---|---|
| 1 | 2026-12-29 | F3 | The skeleton is copied from Sophidora, which has Gidora's foundation already trimmed. | The code is reviewed and tested, without the issue tracker. [Design](../superpowers/specs/2026-12-29-f3-skeleton-from-gidora-design.md) |
| 2 | 2026-12-29 | F3 | No shared library. A fix in shared code is checked against the sibling projects by hand. | Four young projects change too fast to agree on one. NOTICE records the commits. |
| 3 | 2026-12-29 | F3 | Our own API is under `/api/serenehr/1`. Every unknown path under `/api` answers 404 in JSON, never with the web app. | A program must not take a page for an answer. |
