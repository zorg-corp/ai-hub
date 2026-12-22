@AGENTS.md

## Специфика Claude Code
* Очереди задач и рабочие отчеты агентов изолированы в `.ai-workspace/` (в `.gitignore`).
* Архитектурные аудиты и ADR сохраняются в `docs/audits/` и `docs/adr/` (фиксируются в Git).
* В `git worktree` задавайте `AI_WORKSPACE_ROOT` на основной checkout и запускайте `claude` с доступом к этому каталогу (`--add-dir`); исходный код правится в текущем worktree.
