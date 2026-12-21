# Page coverage

Measured with `make coverage-web` (Vitest, v8). The first spec asked for it before anything is built on copied components.

| Date | Ticket | Statements | Branches | Functions | Lines |
| --- | --- | --- | --- | --- | --- |
| 2026-12-17 | skeleton | 92.3% | 93.5% | 92.3% | 97.0% |

Uncovered at the skeleton: the abort guard in `App.tsx`, a body that isn't JSON in `api.ts`, and a browser that refuses storage in `token.ts`.
