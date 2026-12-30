# devops

Горизонтальный плагин инфраструктуры для Docker-first контура (Environment-Agnostic): `langgraph-server` и сервисы приложения работают в контейнерах без завязки на WSL, а гибридный запуск процессов на хосте WSL — только локальный dev-режим отладки. Docker Compose, healthcheck, секреты и чек-лист безопасности. Не зависит от `core-workflow` и не меняет конвейер ролей.

* **Агент:** `@agent-devops:devops-engineer` — Dockerfiles, Docker Compose с `healthcheck` и `depends_on: service_healthy`, `.env` и секреты, скрипты запуска. Пишет инфраструктурные файлы, конфиги и скрипты; прикладной код реализует `coder`.
* **Скиллы:**
  * `docker-compose-stack` — фоновый справочник по compose-стендам, healthcheck и порядку запуска сервисов.
  * `hybrid-wsl-runtime` — фоновый справочник по Docker-first рантайму: контейнеры для `langgraph-server` и сервисов приложения, локальный гибридный dev-вариант, файловая система, Makefile и скрипты.
  * `/devops:infra-security-checklist` — публичный чек-лист: запрет секретов в compose, запрет публикации портов БД на `0.0.0.0`, корректный `.gitignore`.

[← Назад к индексу плагинов](../plugins.md)
