# ai-platform-stack

Стековой плагин локальной AI-платформы: LangGraph-графы, Langfuse v3 и `agent-chat-ui`. Не зависит от `core-workflow` и не меняет конвейер ролей и FSM оркестратора.

* **Агент:** `@agent-ai-platform-stack:ai-platform-engineer` — LangGraph-графы на `ChatOpenAI` / `ChatAnthropic` с `interrupt`, наблюдаемость Langfuse v3 и интеграция Next.js UI. Агент standalone и вне очереди задач; инструменты `Read, Write, Edit, Bash, Glob, Grep`, без фиксированной модели и без `hooks`, `mcpServers` и `permissionMode`. Модель задаётся в `subagentModels` файла `project-skeleton/.claude/settings.json`.
* **Скиллы:**
  * `langgraph-cli-runner` — фоновый справочник по сборке графа, основному паттерну `ChatOpenAI` / `ChatAnthropic` + `load_dotenv()`, разделению компиляции для `langgraph dev` и standalone/production checkpointer (`PostgresSaver` / `SqliteSaver`), `interrupt` и `Command(resume)`, Docker-first окружению (`python:3.12-slim` + `uv` + `git`, пути и URL через `.env`) и опциональному `claude -p` через `subprocess`.
  * `langfuse-v3-observability` — фоновый справочник по self-hosted контуру v3 на PostgreSQL, ClickHouse, Redis и MinIO с одноразовым `minio-init` для бакетов `events` и `media`, `CallbackHandler`, `get_client().flush()` и переменным окружения.
  * `agent-chat-ui-integration` — фоновый справочник по Next.js UI: контракт состояния с `add_messages` и `*state["messages"]`, установка `pnpm` через `corepack enable`, подключение к LangGraph Server, обработка `interrupt` и возобновление графа, архивный статус `agent-chat-ui` и рекомендация `useStream` / `assistant-ui` / `AI Elements`.
* **Почему нет `security-reviewer`:** атомарный шаг `exec-step` требует ровно одного включённого провайдера роли, а второй `security-reviewer` приводит шаг к `status: failed`. Поэтому роль-провайдер в плагине не создаётся: инфраструктурная безопасность закрывается публичным скиллом `/devops:infra-security-checklist` (запрет секретов в compose, запрет публикации портов БД на `0.0.0.0`, корректный `.gitignore`).
* **Порядок инициализации пилота:** `docker-compose.yml` для Langfuse v3 и LangGraph создаётся до запуска `bin/init-project.sh --stack=ai-platform`; профиль подключает `ai-platform-stack` и автоматически `devops`. Строка «Инфраструктура» в `AGENTS.md` и `INFRA_DESCRIPTION` правятся вручную. Реальный запуск Langfuse, LangGraph и `agent-chat-ui` выполняется на внешнем пилоте и в гейте репозитория не воспроизводится.

[← Назад к индексу плагинов](../plugins.md)
