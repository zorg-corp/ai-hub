# ml-engineering

Пайплайн для задач машинного обучения, ранжирования (Learning to Rank / RecSys), инженерии признаков и управления ML-инфраструктурой.

* **Агенты (`@agent-ml-engineering:<role>`):**
  * `ml-infra-architect` — проектирование и проверка Docker-инфраструктуры, сервисов хранения/вычислений (ClickHouse, Spark, MLflow, Qdrant/векторные БД) и воспроизводимости окружения.
  * `ml-data-engineer` — генерация синтетических данных, проектирование ETL/ELT-пайплайнов, feature engineering (PySpark, SQL) и контроль качества/утечек данных (data leakage).
  * `ml-ranking-scientist` — постановка ML-экспериментов, обучение и тюнинг моделей (CatBoost, LightGBM, XGBoost), выбор метрик ранжирования (NDCG, MAP, MRR) и трекинг в MLflow.
* **Команды и скиллы (`/ml-engineering:<skill>`):**
  * `/ml-engineering:ml-env-up` — поднятие и проверка работоспособности локального ML-стенда и инфраструктурных контейнеров.
  * `/ml-engineering:ml-experiment` — запуск воспроизводимого цикла эксперимента (подготовка фичей → обучение → валидация → логирование артефактов в MLflow).

[← Назад к индексу плагинов](../plugins.md)
