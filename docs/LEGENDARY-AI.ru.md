# Legendary AI в terex

Сайт `ai.legendary-trio.me` (репозиторий `legendary-ai`) продаёт доступ к нейросетям через OpenRouter. Его настройки и расход живут в terex.

| Что | Где в terex | Как работает |
|---|---|---|
| Ключ OpenRouter | **AI → карточка «Legendary AI: ключ OpenRouter»** | Ключ только на запись: FE-мост (`/api/legendary-ai/openrouter/key`) отправляет его в admin-API сервиса, тот проверяет ключ в OpenRouter и хранит зашифрованным (AES-GCM, `SETTINGS_KEY`) в своей БД. Наружу отдаётся маска. Отдельный от внутренних ключей terex. |
| Настройки | **Legendary AI → Настройки сайта** | Наценка (×), кредитов за $1, минимальный баланс, RPM на ключ, режим обслуживания. Применяются в течение 15 с. |
| Расход и выручка | **Legendary AI → Расход и выручка** | Запросы, токены, затраты OpenRouter (USD), списано с клиентов (кредиты), маржа по моделям и дням, топ пользователей. |

## Как это связано
- FE-мост: `FE/src/app/api/legendary-ai/[...path]/route.ts` + `lib/legendary-ai-proxy.ts`. Проверяет сессию оператора (ltID, домен `legendary-trio.me`), CSRF по Origin, пропускает только список маршрутов (`settings`, `openrouter`, `openrouter/key`, `spend`, `search`, `documents`, `presets`) и ходит в `LEGENDARY_AI_URL/internal/admin/*` с `LEGENDARY_AI_ADMIN_TOKEN`.
- Переменные terex-fe: `LEGENDARY_AI_URL` (ConfigMap `terex-fe-config`), `LEGENDARY_AI_ADMIN_TOKEN` (секрет `terex-fe-ltid`, ключ Infisical `TEREX_LEGENDARY_AI_ADMIN_TOKEN` — тот же, что читает `legendary-ai-secret`).
- `/internal/*` у Legendary AI в ingress не публикуется, доступен только из кластера.
- Баланс клиентов, тарифы и подписки — в ltID (`auth.legendary-trio.me`, его админ-дашборд для `ceo@` и `cto@`), не в terex.

## Страницы раздела Legendary AI

В боковом меню (Admin → Legendary AI) две страницы:

- **Настройки и расход** (`/admin/legendary-ai`): минимальный баланс, лимит запросов на ключ, режим обслуживания, расход и маржа. Наценка и курс кредита меняются в ltID.
- **Роли и стили** (`/admin/legendary-ai/presets`, `/internal/admin/presets`): кнопки ролей чата и стилей картинок; эмодзи, slug, название, промпт, видимость и порядок. Сохранение заменяет весь список; сервис отклоняет дубли slug, `custom`, пустые тексты и более 40 пресетов одного вида.

**Режимы** (модели, наценка, лимиты) настраиваются не здесь, а в **дашборде ltID** (вкладка Legendary AI, тариф «Кредиты»): FREE, FREE+, FAST, SMART, GENIUS, GENERATION PICTURE, GENERATION VIDEO, GENERATION AUDIO, WEB SEARCH, DOCS и API (в том числе токены в день для FREE через API). Мост terex пропускает к сервису только `settings`, `openrouter`, `openrouter/key`, `spend` и `presets`.

Бот подхватывает изменения в течение 30 секунд.
