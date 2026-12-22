# time-tracking

Плагин учитывает чистое рабочее время по задачам из очередей `core-workflow`: ведёт интервалы `work_intervals` в YAML-шапке файла задачи, пересчитывает `duration_min`, `intervals_count` и `by_agent` и строит аналитику спринта.

## Хуки

Скрипт `hooks/track-intervals.py` регистрируется в `hooks/hooks.json` на события:

| Событие | Назначение |
| :--- | :--- |
| `PreToolUse` (все инструменты) | Heartbeat активности, быстрый recovery по известным активным интервалам и возобновление интервала после recovery. |
| `PostToolUse` (все инструменты) | Правка файла задачи (`Edit`, `MultiEdit`, `Write`) обновляет интервалы; остальные инструменты — heartbeat, быстрый recovery и возобновление интервала. |
| `UserPromptSubmit` | Heartbeat, полная сверка файлов задач, recovery зависших интервалов и возобновление интервала после recovery. |
| `SessionStart` | Полная сверка файлов задач и recovery после запуска или аварийного завершения; интервал не возобновляется. |
| `SessionEnd` | Немедленное закрытие открытого интервала текущей сессии временем `now`; интервал не возобновляется. |
| `Stop` | Heartbeat и recovery; интервал не закрывается и не возобновляется. |

Все события передают имя хука аргументом и дополнительно читают `hook_event_name` из payload. Скрипт всегда завершается кодом `0`, ничего не пишет в stdout/stderr и не блокирует инструменты.

## State-файл

Вспомогательное состояние хранится в `$WORKSPACE_ROOT/.ai-workspace/time-tracking/state.json`, где `WORKSPACE_ROOT` — `AI_WORKSPACE_ROOT`, если переменная задана, иначе текущая рабочая директория. Для правки файла задачи состояние пишется в `.ai-workspace`, которому принадлежит задача (префикс пути до `/.ai-workspace/tasks/`).

```json
{
  "version": 1,
  "sessions": {
    "<session_id>": {
      "worktree": "/abs/cwd",
      "task_path": "/abs/.ai-workspace/tasks/sprint-01/coder/0001-example.md",
      "last_seen_at": "2026-12-22T13:00:00+00:00"
    }
  },
  "active_intervals": {
    "/abs/.ai-workspace/tasks/sprint-01/coder/0001-example.md": {
      "session_id": "<session_id>",
      "worktree": "/abs/cwd",
      "agent": "core-workflow:coder",
      "interval_start": "2026-12-22T12:55:00+00:00",
      "last_activity_at": "2026-12-22T13:00:00+00:00"
    }
  },
  "suspended_intervals": {
    "/abs/.ai-workspace/tasks/sprint-01/coder/0001-example.md": {
      "session_id": "<session_id that owned the closed interval>",
      "worktree": "/abs/cwd",
      "agent": "core-workflow:coder",
      "closed_at": "2026-12-22T13:00:00+00:00",
      "reason": "idle"
    }
  }
}
```

Свойства:

* Файл задачи остаётся единственным источником истины для `work_intervals`, `duration_min`, `intervals_count`, `by_agent` и `active_agent`; state-файл вспомогательный и при потере не меняет формат задач.
* Ключ `suspended_intervals` необязателен: `version` остаётся `1`, отсутствие ключа трактуется как пустой словарь, поэтому старые state-файлы читаются без миграции. Запись якоря означает, что интервал задачи закрыт recovery (`reason: idle`) или `SessionEnd` (`reason: session_end`) и может быть возобновлён на следующем событии активности.
* Запись атомарная (`tempfile` + `os.replace`), JSON защищён отдельной блокировкой `.ai-workspace/.locks/time-tracking-state.lock` через `fcntl.flock(LOCK_EX)`. Блокировка состояния никогда не удерживается при захвате task-лока `.ai-workspace/.locks/<sprint-id>-<NNNN>.lock`.
* Отсутствующий или повреждённый state трактуется как пустой и не роняет хук.
* `.ai-workspace/` уже исключён из Git, отдельная правка `.gitignore` не требуется.

## Блокировки

Все межпроцессные локи рабочего пространства хранятся в `$WORKSPACE_ROOT/.ai-workspace/.locks/`, где `WORKSPACE_ROOT` резолвится так же, как для state-файла. Каноническая схема имён — в `core-workflow:workspace-paths` и ADR `0005-lock-files-centralization`.

| Назначение | Файл | Владелец |
| :--- | :--- | :--- |
| YAML-шапка задачи | `.ai-workspace/.locks/<sprint-id>-<NNNN>.lock` | `time-tracking` и Go `store` — один и тот же файл |
| State учёта времени | `.ai-workspace/.locks/time-tracking-state.lock` | `time-tracking` |

* Имя task-лока строится из пути задачи: сегмент `<sprint-id>` после `/.ai-workspace/tasks/` и номер `<NNNN>` из имени файла. Для пути вне очереди используется детерминированный fallback `task-<sha256(normalized_path)[:16]>.lock`.
* С локом задачи работают и Python-хук, и Go-оркестратор `ai-runner`, поэтому правки шапки сериализуются между процессами; Python и Go блокируют один и тот же inode.
* Порядок захвата: сначала `time-tracking-state.lock`, затем task-лок; state-лок никогда не удерживается при захвате task-лока. `events.lock` и `git-merge.lock` принадлежат Go-компонентам и с локом задачи не пересекаются.
* Двойной лок (старый и новый одновременно) запрещён: легаси-локи прежней схемы (рядом с файлом задачи и рядом с `state.json`) код не читает и не создаёт. После обновления плагина они безвредны и удаляются только при простое с проверкой `flock -n` (вручную, `bin/migrate-workspace.sh` или при архивации спринта); автоматически из хука они не удаляются.

## Heartbeat и привязка к задаче

Heartbeat обновляет `last_activity_at` только у задачи, привязанной к текущему `session_id`. Если `session_id` ещё нет в `sessions`, но в `active_intervals` ровно одна активная задача для текущего `worktree`, она принимается как текущая: обновляется `last_activity_at`, а `session_id` привязывается к ней. При двух и более кандидатах привязка не выполняется, чтобы не затронуть соседнюю параллельную задачу. Если задача привязки отсутствует в `active_intervals` (закрыта recovery), привязка не удаляется и продолжает обновлять `last_seen_at`: она становится якорем возобновления интервала для текущей сессии.

Привязка создаётся и обновляется правкой файла задачи (`status: in_progress` и непустой `active_agent`). При выходе из `in_progress` или пустом `active_agent` запись удаляется; семантика эстафеты агентов и очистки `active_agent` не меняется.

## Отсечение простоя (idle timeout)

Порог простоя задаёт переменная `AI_TIME_TRACKING_IDLE_TIMEOUT_MIN` (минуты, по умолчанию `15`; невалидное значение или `<= 0` заменяется на `15`).

* Базовая метка — `last_activity_at`; если её нет или она не разбирается — `start` открытого интервала.
* Если `now - baseline` больше порога, зависший интервал под task-локом `.ai-workspace/.locks/<sprint-id>-<NNNN>.lock` закрывается временем `baseline`, после чего пересчитываются `duration_min`, `intervals_count` и `by_agent`. Новый интервал открывается от текущего времени при возобновлении работы.
* При закрытии интервала по простою в state пишется якорь `suspended_intervals` с `reason: idle` и `closed_at = baseline`; привязки других сессий к закрытой задаче удаляются, привязка текущей сессии сохраняется. `SessionEnd` пишет якорь с `reason: session_end` и удаляет привязку текущей сессии.
* Область recovery: записи с текущим `session_id` или текущим `worktree`. Для `SessionEnd` — только записи текущей сессии. Чужие `worktree` не сканируются и не изменяются.
* `SessionStart` и `UserPromptSubmit` выполняют полную сверку `$WORKSPACE_ROOT/.ai-workspace/tasks/**/*.md`; `PreToolUse`, `PostToolUse` и `Stop` идут быстрым путём только по `active_intervals`.
* Открытый интервал без записи в state (legacy или потеря state) старше порога закрывается в собственном `start` с нулевой длительностью; более свежий берётся на учёт с `last_activity_at = start`.

## Возобновление на событиях активности

После idle recovery или `SessionEnd` задача остаётся `in_progress` с непустым `active_agent`, но её интервал уже закрыт. Чтобы второй рабочий отрезок не терялся, хук возобновляет интервал на событиях активности: `UserPromptSubmit`, `PreToolUse`, `PostToolUse`.

* **Выбор задачи.** Сначала используется привязка `sessions[<session_id>].task_path`. Если её нет — единственный якорь `suspended_intervals` с текущим `session_id`, затем единственный якорь с текущим `worktree`. При нуле или двух и более кандидатах возобновление пропускается, state и файл задачи не меняются.
* **Проверка задачи.** Задача перечитывается под task-локом `.ai-workspace/.locks/<sprint-id>-<NNNN>.lock`: требуются `status: in_progress` и непустой `active_agent`. Иначе привязка и якорь удаляются, интервал не открывается.
* **Открытие интервала.** Если последний интервал уже открыт, дубликат не создаётся — запись только регистрируется в state. Если интервал закрыт, добавляется `{start: now, agent: active_agent}` с пересчётом `duration_min`, `intervals_count` и `by_agent`; `active_agent` файла задачи не меняется.
* **Регистрация.** Под отдельной блокировкой state записываются `active_intervals` и `sessions`, после чего якорь `suspended_intervals` удаляется. Блокировка state не удерживается при захвате task-лока.
* **Идемпотентность.** Повторные события при уже зарегистрированном `active_intervals` только обновляют `last_activity_at` через heartbeat и не создают третий интервал.
* `SessionStart`, `Stop` и `SessionEnd` интервал не возобновляют: `SessionStart` не означает фактическую работу, `Stop` завершает ход, `SessionEnd` только закрывает интервал сессии.

## Ограничения

* **Долгие инструменты.** `Bash`, который выполняется дольше порога, не даёт событий между `PreToolUse` и `PostToolUse`; такой участок может быть отсечён как простой. Смягчение — heartbeat на обоих событиях и настройка `AI_TIME_TRACKING_IDLE_TIMEOUT_MIN`.
* **Windows.** Без `fcntl` остаётся атомарная замена файлов, но без межпроцессной блокировки; поведение best-effort.
* **Cursor.** Формат `hooks.json` ориентирован на Claude Code; имя события передаётся и аргументом, и из payload, но полный набор событий Cursor не гарантируется.

## Совместимость

* `calc_stats.py` и YAML-схема задач не менялись: незакрытые интервалы по-прежнему дают `0`, восстановленные закрытые интервалы учитываются корректно.
* Поддерживается `AI_WORKSPACE_ROOT` и работа в `git worktree`: код правится в текущем worktree, очереди задач и state находятся в корне рабочего пространства.
* `core-workflow` остаётся работоспособным без установленного `time-tracking`.
