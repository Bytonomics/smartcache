# AGENTS.md

Instructions for AI coding agents working in this repository.

smartcache is a type-safe Go cache library (`github.com/Bytonomics/smartcache`). Users read about it in `README.md` and `docs/`.

## The agent skill: keep it up to date

This repository ships an agent skill, `skills/using-smartcache/`. Users install it with `npx skills add Bytonomics/smartcache`. It teaches their agents how to set up, use and review SmartCache. It is deliberately small: `skills/using-smartcache/SKILL.md` (the model and pointers) and five files under `references/`: `using-the-cache.md` (usage, errors, when to use), `features.md` (jitter, negative caching and the other features), `alias-groups.md`, `reviewing-a-codebase.md` and `testing-your-caches.md`. Each ends with a 2 or 3 line "Source" note. All skill files together stay within 1,500 tokens (4,500 bytes, check with `wc -c`). A change that needs more requires the owner's permission and a written justification. Long explanations live in `docs/`. Do not copy them into the skill. Link to the docs page instead, and do not add more files to the skill.

**Always keep the skill in step with the repository.** A change is not finished until the skill describes it. Update the skill in the same change as the code.

Update the skill whenever you change any of these:

- An exported function, method, type, option, constant or error, including its signature or its name.
- Behaviour: what a method returns, which errors it returns and in which order it checks its arguments, outcomes, defaults, TTL and jitter rules, eviction rules.
- Key formats, metric names, or the stores (`memstore`, `redisstore`) and their requirements.
- The docs in `docs/` or `README.md`, when a claim they make is also in the skill.

How to update it:

1. Find every skill file that mentions the thing you changed. Search `skills/using-smartcache/` for the old name, signature or behaviour. Fix each hit.
2. Keep the skill within the 4,500 byte budget for all its files together.
3. State in the skill only behaviour that a test covers. When you add behaviour, add its test in the same change.
4. When you rename or remove an exported name, replace every use of the old name with the new one. Do not record the old name.
5. When you add, rename or remove a page in `docs/`, update the docs links in the skill files.
6. Copy Go snippets from code that compiles (`examples/`, tests, docs). Do not invent signatures.
7. If the skill's scope changes, update `docs/ai-agents.md` and the prompts in `README.md` too.

Rules for every file under `skills/`:

- The skill is an evergreen guide to using the library as it is. It is not release notes, a changelog or a history. Never write versions, release names, renames, "previously", "no longer", "now", "planned" or "not yet". State what the library does and what to do.
- Write for an agent reader. Use short, active sentences.
- Use no em dashes and no en dashes.
- Use relative links only between files inside the skill folder. Use absolute GitHub URLs for everything else, because the skill is copied into other projects.
- Check that every link, file name and identifier you wrote exists.

## The vocabulary

`GLOSSARY.md` is the vocabulary of this library.
Use its terms in code, docs, comments and the skill.
Change a term only through `GLOSSARY.md`.
Rename every identifier of that term in the same change.

`docs/design.md` records the scenarios (S), rules (R), seams and checks (C) of the library.
Every scenario and rule there names the tests that prove it.
When you add or change a rule, add or change its test row in the same change.

## Build and test

Use the Makefile targets. Run `make help` for the full list.

| Target | Purpose |
|---|---|
| `make build-check` | Build all code and vet it |
| `make fmt-check` | Check formatting |
| `make lint` | Run golangci-lint |
| `make unit-test-coverage` | Run all tests with the race detector and the coverage threshold |
| `make test-run RUN=TestName PKG=./path` | Run selected tests |

`RUN` is a regular expression. Quote it when it holds a pipe: `make test-run RUN='TestA|TestB' PKG=.`

Test logs and coverage files go to `test-outputs/` by default. Set `OUTPUT_DIR=<dir>` to change that.

`examples/` is a separate Go module with its own `Makefile` (`make -C examples build-check`, `make -C examples run-quickstart`).
