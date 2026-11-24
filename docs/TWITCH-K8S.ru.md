# Twitch collector на стейдже

Все Kubernetes-ресурсы Terex, включая Twitch collector, принадлежат
[lt-inc/k3s](https://github.com/lt-inc/k3s). Terraform создаёт Deployment,
Service, ConfigMap, InfisicalSecret, подготовку БД, ingress и права доступа.
Здесь находятся код четырёх приложений, Docker images и workflow их выпуска.
GitHub Actions только обновляет images существующих Deployment и ждёт rollout.

Короткая инструкция для оператора: [как включить collector и смотреть логи](TWITCH-COLLECTOR.ru.md).
Новые потоки и порядок перехода с миграцией `004_twitch_flows`:
[Twitch → YouTube](TWITCH-FLOWS.ru.md).

Инструкции по первому запуску и переходу с прежнего CI-развёртывания:
[runbook k3s](https://github.com/lt-inc/k3s/blob/master/docs/terex-twitch-rollout.md).
Применять инфраструктуру нужно с отдельным kubeconfig LT-Inc. Не используйте
случайный текущий Kubernetes context. CI должен оставаться остановленным на весь
промежуток Terraform `plan → apply`, иначе сохранённый plan может вернуть старый image.

## Секреты

Реальные значения хранятся в [Infisical](https://infisical.legendary-trio.me),
проект `lt-inc-secret-manager-1gm1`, окружение `staging`, путь `/`.
Kubernetes Operator переносит только явно объявленные поля в Secrets namespace
`admin`. Локальный `.env` нужен Docker Compose и не читается Kubernetes.

| Поля Infisical | Назначение |
|---|---|
| `TWITCH_CLIENT_ID`, `TWITCH_CLIENT_SECRET` | Реальные credentials приложения из Twitch Developer Console |
| `COLLECTOR_DB_PASSWORD` | Пароль ограниченной роли `twitch_collector`; из него CR собирает collector `DATABASE_URL` |
| `TEREX_SERVICE_TOKEN` | Collector → main-be: чтение настроек и импорт |
| `COLLECTOR_SERVICE_TOKEN` | Main-be → collector: управление через панель |
| `TEREX_ADMIN_USERNAME`, `TEREX_ADMIN_PASSWORD` | Внутренние credentials FE → main-be, не второй пользовательский вход |
| `ADMIN_BASIC_AUTH_HTPASSWD_LINE_TEREX` | Существующий пользовательский вход через Traefik |
| `POSTGRES_USER`, `POSTGRES_PASSWORD` | Существующее административное подключение, доступно только Job подготовки БД |
| `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET` | Google Web OAuth client для подключения нового YouTube-аккаунта; отдельный `terex-youtube-oauth` только у GPU worker |

Не заменяйте действующие значения при переходе. Генерировать можно только
отсутствующие служебные пароли и токены. Twitch credentials выдаёт провайдер.
Для нового `COLLECTOR_DB_PASSWORD` используйте случайную URL-safe строку;
например, hex от 32 случайных байт. Изменение Secret само по себе не меняет
пароль роли PostgreSQL и не перезапускает Pod.

Для подключения нового YouTube-аккаунта у Google Web OAuth client должен быть
разрешён redirect `https://admin.legendary-trio.me/api/accounts/oauth/callback`.
Google credentials нельзя сгенерировать: возьмите существующую пару в Google
Cloud Console. Они необязательны для старых jobs с уже сохранённым auth-файлом.
После первой синхронизации `terex-youtube-oauth` перезапустите GPU Deployment,
чтобы он прочитал env-секреты.

Collector получает собственный DSN, Twitch credentials и два служебных токена.
Общие MinIO credentials, YouTube credentials, RabbitMQ и административный
пароль PostgreSQL ему не передаются. Объекты загружаются через ограниченные
presigned URL импорта Terex.

## Вход и взаимодействие приложений

Оператор входит один раз через существующий Traefik Basic Auth на
`https://admin.legendary-trio.me`. При `FE_AUTH_MODE=traefik` панель принимает
признак проверенного входа от Traefik, а серверный `/api` proxy отправляет
собственные внутренние Basic credentials в main-be. Пользовательский
Authorization не пересылается. Сетевая политика разрешает обращения к FE только
от Traefik. Серверные credentials не добавляются в браузерные ответы или bundle.

Вместо Traefik Basic Auth можно включить вход через ltID (`auth.legendary-trio.me`): `FE_AUTH_MODE=ltid`.
Панель сама проводит оператора через ltID (authorization code + PKCE), проверяет подпись `id_token` по JWKS и пускает только почты из
`LTID_ALLOWED_DOMAINS` (любой адрес `@домен`, без поддоменов) или `LTID_ALLOWED_EMAILS` (точные адреса); правила сверяются на каждый запрос. Сессия — подписанная cookie `terex_session` на 12 часов; серверный `/api`
proxy по-прежнему отправляет внутренние Basic credentials в main-be. Нужны переменные `LTID_PUBLIC_URL`, `LTID_INTERNAL_URL`,
`LTID_CLIENT_ID`, `LTID_CLIENT_SECRET`, `LTID_ALLOWED_DOMAINS` и/или `LTID_ALLOWED_EMAILS`, `SESSION_SECRET` (≥32 символов), `APP_PUBLIC_URL`; пока что-то не задано,
панель закрыта (503/401). Заголовок Traefik и Authorization в этом режиме не учитываются. Пути `/auth/ltid/{start,callback,logout}`
обслуживает сама панель.

Без Traefik используйте локальный `FE_AUTH_MODE=basic` с одинаковыми
`ADMIN_USERNAME` / `ADMIN_PASSWORD` у FE и main-be. Режим `traefik` нельзя
включать для самостоятельно выставленного в интернет FE.

| Соединение | Адрес |
|---|---|
| FE и collector → main-be HTTP | `http://terex-be.admin.svc:8000` |
| Main-be → collector | `http://terex-twitch-collector.admin.svc:8080` |
| Main-be → GPU worker | `terex-gpu-be.admin.svc:9090` |
| GPU worker → workflow callbacks | `terex-be.admin.svc:9091` |
| Collector → PostgreSQL | `postgres.infra.svc:5432/main`, роль/схема `twitch_collector` |

Collector обращается к main-be напрямую, обходя пользовательский ingress.
Его Bearer-токен не разрешает одобрение или публикацию. Collector Service не
имеет публичного ingress.

`APP_PUBLIC_URL=https://admin.legendary-trio.me` задаёт Origin и Google callback.
Точный GET `/api/accounts/oauth/callback` доступен без Basic Auth и проверяется
backend по одноразовому OAuth state. Остальные запросы требуют входа.
Настройка YouTube описана в [PUBLISHING.ru.md](PUBLISHING.ru.md).

## Выпуск и проверка

После подготовки k3s слияние Terex PR в `master` запускает сборку четырёх
образов и обновление `terex-be`, `terex-gpu-be`, `terex-fe`,
`terex-twitch-collector`. `workflow_dispatch` также обновляет все четыре
приложения на том же стейдже и не создаёт отдельную preview-среду.
Версии фиксируются тегом коммита; Terraform сохраняет текущий image при
изменении инфраструктуры. Изменение env-секретов требует отдельного rollout
из k3s, даже если тег приложения остался прежним.

Проверьте один вход в панель, состояние collector и наличие Twitch credentials.
Затем создайте ручной поток с подтверждённым YouTube-каналом и двумя Twitch-источниками,
сохраните настройки и включите сбор. «Проверить сейчас» запускает discovery; подходящий клип проходит
download → import → render и появляется как готовый черновик с preview.
Пустая выборка сама по себе не означает ошибку. По умолчанию публикация требует
просмотра и одобрения конкретной версии; автоматический режим включается отдельно в потоке.

Подготовка БД — отдельный версионный Job k3s без TTL. Обычный выпуск приложения
его не пересоздаёт. При изменении скрипта или явной повторной инициализации
создаётся новая версия; данные и очередь не удаляются.

| Симптом | Проверка |
|---|---|
| Pod ожидает конфигурацию | Синхронизация InfisicalSecret и наличие требуемых ключей |
| Init Job завершилась ошибкой | Адрес PostgreSQL, база `main`, административные права и совпадение collector пароля |
| Внутренняя авторизация backend не работает | Совпадение `terex-operator` у FE и main-be; новый браузерный пароль вводить не нужно |
| Панель не видит collector | Service/endpoints, `COLLECTOR_URL` и согласованные служебные токены |
| Import не завершается | Upload URL, MinIO, RabbitMQ, GPU Service 9090 и workflow Service 9091 |
| Preview не открывается | Публичный MinIO endpoint, HTTPS и доступность presigned URL из браузера |

Остановка в разделе Twitch прекращает новые проверки и скачивания, сохраняя
импорты и очередь. Она не отменяет уже одобренные публикации: ими управляет
календарь Terex. При обновлении приложения состояние восстанавливается из БД;
временные файлы в ограниченном `emptyDir` могут быть скачаны заново.

## Логи collector

Collector использует общий `proto/telemetry`, как main-be и GPU worker.
В k3s `terex-twitch-collector-config` задаёт `LOG_LEVEL=info`, `LOG_FORMAT=text`
и отправку traces в Tempo. Логи stdout собираются Promtail в Loki с
`service="twitch-collector"`; dashboard **Terex Twitch Collector** находится
в папке **Terex**. Стейджевые JSON dashboard и их подключение Terraform находятся
в `k3s/monitoring/dashboards/`; локальные dashboard Terex — отдельные.

После первого применения новых настроек Promtail перезапустите его DaemonSet:
его ConfigMap смонтирован через `subPath` и не обновляет уже работающие Pod.
Используйте тот же явно выбранный kubeconfig LT-Inc:

```bash
kubectl --kubeconfig <LT-Inc-kubeconfig> -n monitoring rollout restart daemonset/promtail
```
