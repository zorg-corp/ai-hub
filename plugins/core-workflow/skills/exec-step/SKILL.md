---
name: exec-step
description: Атомарно выполняет один шаг конвейера для одной задачи через вызов ровно одного субагента (для внешних детерминированных оркестраторов).
argument-hint: "<sprint-id>/<NNNN> --role=<coder|tester|reviewer|security-reviewer>"
disable-model-invocation: true
allowed-tools: Read, Glob, Grep, Edit, Write, Bash, Agent
---

Перед началом работы обязательно прочитай и строго соблюдай общие стандарты из файла `${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}/rules/shared-standards.md`.

# Атомарный шаг конвейера (`exec-step`)

Твоя роль — **исполнитель одного атомарного шага**. Ты не управляешь всей очередью и не строишь план спринта: внешний детерминированный оркестратор (`claude -p` + `git worktree`) сам выбирает задачу и последовательность шагов. За один вызов ты запускаешь ровно одного субагента и фиксируешь результат.

Загрузи справочники `core-workflow:workspace-paths`, `core-workflow:work-queue` и `core-workflow:task-reports` и действуй строго по ним.

**Headless-режим:** ты работаешь без интерактивного пользователя. Не задавай вопросов и не жди ответа в чате. При критической неоднозначности или нехватке требований переведи задачу в `status: blocked` и зафиксируй причину в отчёте/вердикте, после чего заверши шаг с результатом `blocked`.

## Шаг 0: Разбор и валидация аргументов
1. Разбери `$ARGUMENTS`:
   * цель — `<sprint-id>/<NNNN>` (формат `<sprint-id>` — по `core-workflow:workspace-paths`);
   * обязательный флаг `--role=<coder|tester|reviewer|security-reviewer>` (допускается также форма `--role <значение>`).
2. Если аргументы отсутствуют, неоднозначны или роль не входит в список — не изменяй файлы и заверши шаг с `ok: false` и `status: "failed"`.
3. Определи корень рабочего пространства по правилу `AI_WORKSPACE_ROOT` из `core-workflow:workspace-paths`.

## Шаг 1: Поиск задачи и проверка предусловий
1. Найди ровно один файл задачи с номером `<NNNN>` в директориях очередей ролей `coder` и `tester` указанного `<sprint-id>` (пути — по `core-workflow:workspace-paths`). Если файлов несколько или ни одного — заверши шаг с `status: "failed"` без изменения файлов.
2. Прочитай актуальную YAML-шапку задачи: `role`, `status`, `depends_on`, `statement_path`, `report_path`.
3. Проверь совместимость роли шага:
   * `coder` — только для задачи с `role: coder` или для возврата на доработку (`status: review`/`blocked`);
   * `tester` — для задач `coder` и `tester`;
   * `reviewer` и `security-reviewer` — для задач в статусах `review` или `in_progress`.
   * Если предусловие не выполнено — заверши шаг с `status: "failed"` и причиной, не изменяя задачу.
4. Зависимости `depends_on` не планируй и не блокируй: порядок запуска задач — ответственность внешнего оркестратора.

## Шаг 2: Старт шага и учёт времени
1. Непосредственно перед делегацией перечитай YAML-шапку (не используй ранее прочитанную копию) и запомни исходный `status` задачи: он понадобится для финализации (восстановление после `security-reviewer` с `APPROVED`).
2. **Одной правкой файла** (одним `Edit` или `Write`) установи `status: in_progress` и `active_agent`:
   * `core-workflow:coder`, `core-workflow:tester`, `core-workflow:reviewer` — для соответствующих ролей;
   * `<plugin>:security-reviewer` — для выбранного плагина стека.
3. Изменяй только `status` и `active_agent`; все остальные поля, включая `work_intervals`, `duration_min`, `intervals_count`, `by_agent`, `statement_path` и `test_cases`, сохраняй без изменений.
4. Не обходи `Edit`/`Write` через `Bash` (`sed`, `python`, `awk`): от них зависит хук `time-tracking`.
5. Если задача уже в `in_progress` и `active_agent` совпадает с нужным значением — повторно шапку не правь.

## Шаг 3: Вызов ровно одного субагента
Вызови инструмент `Agent` ровно один раз с соответствующим `subagent_type`:
* `coder` → `core-workflow:coder`;
* `tester` → `core-workflow:tester`;
* `reviewer` → `core-workflow:reviewer`;
* `security-reviewer` → единственный включённый в проекте плагин стека, предоставляющий агента `security-reviewer` (определи по настройкам включённых плагинов проекта). Если таких плагинов несколько или ни одного — не угадывай: заверши шаг с `status: "failed"` и перечнем кандидатов.

Передай субагенту:
* абсолютный путь к файлу задачи;
* значение `AI_WORKSPACE_ROOT` (если задано) и требование использовать артефакты из него, а код править в текущем `cwd`;
* `statement_path`, `report_path` и путь к файлу вердикта роли: если для роли, совпадающей с `role` задачи, задан `report_path`, используй его; иначе — стандартный путь вердикта по `core-workflow:workspace-paths`;
* пути к отчётам/вердиктам предыдущих этапов, если они существуют;
* headless-инструкцию: не задавать вопросов, при критической неоднозначности — `status: blocked` и причина в отчёте/вердикте.

## Шаг 4: Проверка результата
1. Для `coder` проверь наличие отчёта по `report_path` (или по стандартному пути отчёта `coder` из справочника путей).
2. Для `tester`, `reviewer` и `security` проверь наличие файла вердикта по пути, определённому с учётом приоритета `report_path` из `core-workflow:workspace-paths`, и валидное поле `verdict` по шаблону `verdict.md`.
3. Для `security-reviewer` субагент не имеет прав записи: сохрани возвращённый им Markdown-документ в файл вердикта `security` сам (без code fence, с YAML frontmatter).
4. Если субагент вернул валидный Markdown-документ, но не записал файл, сохрани этот документ по ожидаемому пути (для `coder` — в отчёт, для остальных — в вердикт).
5. Если файл отсутствует и восстановить его из ответа агента нельзя:
   * переведи задачу в `status: blocked`;
   * создай минимальный отчёт/вердикт с `verdict: BLOCKED` и причиной «агент не сформировал отчёт»;
   * заверши шаг с `status: "blocked"`.

## Шаг 5: Финализация статуса
Приведи задачу к целевому статусу, изменяя только `status` и `active_agent` одной правкой файла:
* `coder`: `review` (успех) или `blocked`;
* `tester`: `PASS` → `review`; `FAIL` → `blocked`;
* `reviewer`: `APPROVED` → `done`; `CHANGES_REQUESTED` → `in_progress` с `active_agent: ""`; `BLOCKED` → `blocked`;
* `security-reviewer`: `APPROVED` → восстановить запомненный на Шаге 2 исходный `status`; `CHANGES_REQUESTED` → `in_progress` с `active_agent: ""`; `BLOCKED` → `blocked`.

При выходе из `in_progress` удаляй ключ `active_agent`; при возврате в `in_progress` оставляй `active_agent: ""` (ключ не удаляй). Если субагент уже привёл задачу к нужному статусу и очистил `active_agent`, повторно шапку не правь.

## Шаг 6: Итоговый контракт для внешнего оркестратора
Последней строкой ответа выведи ровно одну машиночитаемую JSON-строку без Markdown-обёртки:

```text
EXEC_STEP_RESULT {"sprint":"<sprint-id>","task":"<NNNN>","role":"<role>","status":"<status>","verdict":<value|null>,"report":"<path|null>","ok":true}
```

При ошибке или блокере используй `"ok": false`, `"status": "failed"`/`"blocked"` и добавь поле `"reason": "<краткая причина>"`. Не добавляй после этой строки никакого текста.
