---
name: langfuse-v3-observability
description: Фоновый справочник по Langfuse v3: self-hosted compose на PostgreSQL, ClickHouse, Redis, MinIO и minio-init, callback-хендлер LangChain и flush клиента, переменные окружения и отличия от v2.
user-invocable: false
---

Перед началом работы обязательно прочитай и строго соблюдай общие стандарты из файла `${CLAUDE_PLUGIN_ROOT:-$CURSOR_PLUGIN_ROOT}/rules/shared-standards.md`.

# Справочник по наблюдаемости Langfuse v3

Применяй эти правила при подключении трейсинга Langfuse к LangGraph-графам и LangChain-приложениям.

## 1. Self-hosted контур v3
* Обязательный состав compose: `postgres`, `clickhouse`, `redis`, `minio` и сервисы Langfuse `web` и `worker`; оба сервиса требуют одинаковых переменных окружения хранилищ.
* PostgreSQL хранит транзакционные данные; ClickHouse хранит трейсы и наблюдения; Redis обслуживает кэш и очередь; MinIO принимает сырые события и медиа.
* Без ClickHouse v3 не работает: в отличие от v2, хранилище трейсов вынесено в ClickHouse и обязательно. Без MinIO не работают загрузка событий и медиа.
* `minio` объявляй с `healthcheck`, а рядом добавляй одноразовый `minio-init`, который создаёт бакеты `events` и `media` и завершается; `web` и `worker` зависят от него с `condition: service_completed_successfully`.
* Каждый долгоживущий сервис объявляй с `healthcheck`, а `web` и `worker` — с `depends_on: service_healthy` для PostgreSQL, ClickHouse и Redis.

```yaml
services:
  minio:
    image: minio/minio
    command: server /data --console-address ":9001"
    healthcheck:
      test: ["CMD", "mc", "ready", "local"]
      interval: 5s
      retries: 20
  minio-init:
    image: minio/mc
    depends_on:
      minio:
        condition: service_healthy
    entrypoint: >
      sh -c "mc alias set local http://minio:9000 $$MINIO_ROOT_USER $$MINIO_ROOT_PASSWORD &&
             mc mb --ignore-existing local/events &&
             mc mb --ignore-existing local/media"
  langfuse-web:
    depends_on:
      clickhouse:
        condition: service_healthy
      minio-init:
        condition: service_completed_successfully
  langfuse-worker:
    depends_on:
      clickhouse:
        condition: service_healthy
      minio-init:
        condition: service_completed_successfully
```

## 2. Ключевые переменные окружения
* Клиент: `LANGFUSE_PUBLIC_KEY`, `LANGFUSE_SECRET_KEY`, `LANGFUSE_HOST` (в новых SDK допустим `LANGFUSE_BASE_URL`).
* Адрес `LANGFUSE_HOST` зависит от плоскости сети: внутри compose-сети — `http://langfuse-web:3000`, с хоста — `http://localhost:3000`.
* ClickHouse: `CLICKHOUSE_URL` (HTTP, порт 8123), `CLICKHOUSE_MIGRATION_URL` (TCP, порт 9000), `CLICKHOUSE_USER`, `CLICKHOUSE_PASSWORD`.
* Redis: `REDIS_CONNECTION_STRING` в формате `redis://[[user][:password]@]host:port/db`.
* Хранилище: `LANGFUSE_S3_EVENT_UPLOAD_BUCKET=events`, `LANGFUSE_S3_MEDIA_UPLOAD_BUCKET=media`, `LANGFUSE_S3_EVENT_UPLOAD_PREFIX`, `LANGFUSE_S3_EVENT_UPLOAD_REGION`, `LANGFUSE_S3_EVENT_UPLOAD_ENDPOINT`, `LANGFUSE_S3_EVENT_UPLOAD_ACCESS_KEY_ID`, `LANGFUSE_S3_EVENT_UPLOAD_SECRET_ACCESS_KEY`, `LANGFUSE_S3_EVENT_UPLOAD_FORCE_PATH_STYLE=true` для MinIO и SeaweedFS.
* Значения храни в `.env` (вне Git), а в репозитории держи `.env.example` с пустыми значениями.

## 3. Callback-хендлер LangChain
* Используй `from langfuse.langchain import CallbackHandler`; это актуальный путь v3, синхронизированный с установленной версией SDK.
* Клиент получай через `from langfuse import get_client`; хендлер создавай один раз на процесс и передавай его в `callbacks` конфигурации вызова.
* Для LangGraph передавай хендлер в `config`: `{"callbacks": [handler], "configurable": {"thread_id": ...}}`, чтобы трейс объединял узлы одного прогона.
* Требуется установленный `langchain-core`; без него импорт `langfuse.langchain` падает.
* Не используй устаревшие импорты v2 (`langfuse.callback`) в новом коде: они несовместимы с v3.

## 4. Завершение коротких прогонов
* В конце короткоживущего CLI-процесса или standalone-скрипта обязательно вызывай `get_client().flush()`, иначе батч событий теряется при выходе.
* Оборачивай вызов в `try/finally`, чтобы flush выполнялся и при ошибке узла, и возвращал управление до `sys.exit`.
* В долгоживущем сервере дополнительно настраивай `flush_at` и `flush_interval`, а не полагайся только на фоновый поток SDK.

## 5. Приватность и маскировка
* Включай маскировку чувствительных полей (функция `mask` клиента) до включения трейсинга в окружении с реальными данными.
* Не отправляй в трейсы секреты, ключи и персональные данные; ограничивай содержимое промтов на уровне приложения.
* Для высоконагруженных стендов настраивай `sample_rate` и батчинг, а не отключай трейсинг полностью.

## 6. Диагностика
* Если трейсы не появляются, проверь ключи, доступность ClickHouse и воркера, статус миграций ClickHouse и наличие бакетов `events` и `media` после `minio-init`.
* Проверь, что `minio-init` завершился с кодом 0: при `condition: service_completed_successfully` сервисы Langfuse не стартуют, пока бакеты не созданы.
* Перед завершением короткоживущего процесса вызывай `get_client().flush()`, иначе батч событий теряется.
* Сверяй версию SDK с установленными зависимостями: имена модулей и хендлеров меняются между мажорными версиями.

## 7. Проверка перед завершением
1. Убедись, что compose содержит `minio` и `minio-init`, а `web` и `worker` ждут `service_completed_successfully`.
2. Прогони один граф с хендлером и проверь появление трейса и наблюдений, включая загрузки в бакеты `events` и `media`.
3. Проверь, что секреты не попали в репозиторий и в логи, а `LANGFUSE_HOST` берётся из `.env` под нужную плоскость сети.
