# The console's contract with the server comes from the server: generated types, recorded refusals

What the server sends the console was written by hand in four places: the Go types, `web/src/api.ts`, the fake server the console's tests run against, and the site's screenshot fixtures. Nothing checked that they agreed. A field renamed in Go still compiled, and the console's tests still passed against the fake's own copy. A rule changed in the server had to be changed in the fake too, along with the sentence it refuses with. So the server is now the one source. `api.ts`'s types are generated from the Go types with `tygo`, run as a Go tool. The generated file is committed, and a Go test fails when it is stale, so `make test-go` catches it. Each refusal (its status and its sentence) is recorded as a golden file by the Go test that reaches it; `CF_UPDATE_REFUSALS=1 go test ./internal/server` writes them anew. The fake serves the recording by name and no longer decides when to refuse. It keeps only the effects a test needs to render the next state.

## Considered options

- **Generated types only:** catches shape drift, but the fake's 34 copied refusal sentences and its rules would still drift.
- **Recorded answers only:** one copy of shapes and sentences, but the TypeScript types would stay hand-written, so the compiler couldn't catch a renamed field in the console's own code.
- **The real server under the console's tests:** the rules would be the server's own, but Vitest would have to start the binary with fake gh, claude and ssh. The testharness suite already tests the real server end to end.
- **A schema both sides are generated from:** a third language to maintain, when the Go types already are the contract.
- **Our own generator over `go/packages`:** no dependency, but we would maintain what `tygo` already does (embedded structs, `omitempty` to optional, comments carried over).

## Consequences

- A field Go always sends is required in TypeScript. In `RepoState`, 19 fields that were optional only so test states could be short become required. Test states are built with builders that fill in defaults and take `Partial` overrides. The console's tests and the site's screenshot fixtures share one builder module, and the fixtures keep only their scene's own values.
- The console drops its handling of `undefined` for fields the server never leaves out.
- A refusal the console's tests use needs a Go test that reaches it. Adding a refusal to the fake means adding or extending that test.
- `api.ts` keeps the call functions and any type the server doesn't send. It re-exports the generated types.
