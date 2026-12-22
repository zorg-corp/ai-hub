# Project Workspace Specifics

Базовые директории (`.ai-workspace/...`), формат архива, роли и статусы наследуются из `core-workflow:workspace-paths`.

## Корень рабочего пространства и worktree
* По умолчанию `.ai-workspace/` находится в корне проекта (`cwd`).
* Если задана `AI_WORKSPACE_ROOT`, все пути `.ai-workspace/...` строятся от `$AI_WORKSPACE_ROOT/.ai-workspace/...`; исходный код, `docs/` и git-операции остаются в текущем `cwd`/worktree.
* `AI_WORKSPACE_ROOT` имеет приоритет над локальными значениями корня; остальные локальные переопределения путей сохраняются.
* Каталог `.worktrees/` добавляется в `.gitignore` только при явном запросе (`init-project.sh --worktrees` или `bin/init-worktree.sh`).
* Для `claude -p` сессия должна иметь доступ к `AI_WORKSPACE_ROOT` (например, `--add-dir "$AI_WORKSPACE_ROOT"`).

## Активные модули проекта (`app_id`)
<WORKSPACE_MODULES>

## Клиентские приложения (для триггеров безопасности)
<WORKSPACE_CLIENTS>

## Локальные переопределения путей (если отличаются от дефолтов)
* Не переопределены (используются стандартные пути плагина).
