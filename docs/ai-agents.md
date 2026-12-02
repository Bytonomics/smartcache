---
type: How-to
title: "smartcache: Using SmartCache with an AI agent"
---

# Using SmartCache with an AI agent

This page shows how to give an AI coding agent the SmartCache skill.
The skill teaches the agent how SmartCache works before it writes or reviews any cache code.

The skill is one folder, `skills/using-smartcache`, in this repository.
It works with Claude Code and Codex.

## Install the skill

Run this from your Go project:

```bash
npx skills add Bytonomics/smartcache
```

The command needs Node.js 22.20 or later.
It lets you choose the coding agents to install the skill for.
It installs the skill into the current project.

Add `-g` to install the skill for all your projects:

```bash
npx skills add Bytonomics/smartcache -g
```

Pin a release by adding its tag after the repository name:

```bash
npx skills add Bytonomics/smartcache@v0.1.0
```

## Install by hand

Copy the `skills/using-smartcache` folder from the repository into the skills folder of your agent.

| Agent | Project | All projects |
|-------|---------|--------------|
| Claude Code | `.claude/skills/using-smartcache` | `~/.claude/skills/using-smartcache` |
| Codex | `.agents/skills/using-smartcache` | `~/.agents/skills/using-smartcache` |

## What the skill covers

`using-smartcache` is one skill.
An agent loads it when a Go project depends on `github.com/Bytonomics/smartcache`, or when you ask to add or evaluate SmartCache.

- How to use the cache: setup, which method to call, error handling (including `ErrCacheFailed`), when to use it, and a review checklist.
- The other features: TTL, jitter, namespaces, negative caching, batch reads, prefix eviction, the stores, and tolerating cache failures with a handler.
- Testing: the `Clock` and `RandomSource` options and `memstore.WithClock`.
- Alias groups: one record under several keys.
- Links to the pages in this folder for the details.

## Prompts to try

Open your Go project in your agent, then paste one of these.

### Find where SmartCache can be used

```text
Use the using-smartcache skill. Look through this Go project and find every
place that reads from a source of truth or another slow source on a hot path.
For each one, tell me what caches it today and whether SmartCache would be
a good fit, with the file and line. Say where another approach is the better
choice. Do not change any code.
```

### Review existing SmartCache usage

```text
Use the using-smartcache skill. Review how this project uses SmartCache.
For each cache, check that it sets a TTL. Check that callers treat
ErrCacheFailed as success of the callback. Check that every handler
passed to WithTolerateCacheFailures is non-nil and is quick. Check the eviction
order after writes. Check each alias group and that its type implements
UniqueKeyed. Report findings grouped by file with the file and line, and
say what the one-line fix is. Do not change any code.
```

## If the skill is not installed

Ask the agent to read the skill first:

```text
Read https://raw.githubusercontent.com/Bytonomics/smartcache/main/skills/using-smartcache/SKILL.md
and follow it, then <paste one of the prompts above, without its first sentence>.
```

## Ask an AI

You can also ask a chat assistant about SmartCache without installing anything.
The [README](../README.md) has one link per assistant.
Each link opens ChatGPT, Claude, Perplexity or Grok with a prepared prompt.
The prompt points the assistant at the README and these docs.

The assistant icons are from LobeHub icons (MIT).
The license is in `.github/assets/ai/LICENSE-lobehub-icons.txt`.

## Related

- [concepts.md](concepts.md)
- [error-handling.md](error-handling.md)
