# Install the ReclaimIt user skill

The distributable end-user skill is [`skills/reclaimit/SKILL.md`](../skills/reclaimit/SKILL.md). It guides an agent through read-only ReclaimIt inspection and reviewed cleanup plans. It does not install ReclaimIt, configure an agent, or run commands by itself.

## Choose one supported location

Copy `SKILL.md` manually into the skill directory supported by your agent. Use the `reclaimit` folder name. The paths below are common locations; verify them against the installed agent version because support can change.

| Agent | Project-level location | Personal location |
| --- | --- | --- |
| GitHub Copilot | `.github/skills/reclaimit/SKILL.md` | `~/.copilot/skills/reclaimit/SKILL.md` |
| Codex | `.agents/skills/reclaimit/SKILL.md` | `~/.agents/skills/reclaimit/SKILL.md` |
| Claude | `.claude/skills/reclaimit/SKILL.md` | `~/.claude/skills/reclaimit/SKILL.md` |
| Compatible agent | Its documented project or personal skills directory | Its documented personal skills directory |

Here `~` means the current user’s home directory; use the equivalent location documented by your agent on Windows or other platforms. Do not copy the repository’s `.agents/skills/` contributor workflows as the ReclaimIt user skill. This repository keeps the user skill source under `skills/reclaimit/` so it remains distinct.

## Manual install, update, and removal

1. Select either a project-level or personal-level location above.
2. Create the `reclaimit` folder in that location and copy only `SKILL.md` into it. If a folder already exists, inspect it and merge changes deliberately; do not overwrite unrelated skills.
3. Ask the agent to reload or refresh its skills if its documentation requires that step.
4. To update, compare and manually copy the new `SKILL.md` from this repository.
5. To remove the integration, remove only the `reclaimit` skill folder you installed.

No installer or setup command is provided. Installing this file does not install or run the ReclaimIt binary. When the CLI is unavailable, the skill tells the agent to explain the official [release installation](https://github.com/svg153/reclaimit/releases/latest) and wait for the user.

## Verify the skill

Review the synthetic [prompt evaluations](../skills/reclaimit/evals.md). They check that the agent keeps analysis read-only, preserves unknown and review-only work, stops at dry-run, and requires explicit approval before applying the exact reviewed plan.