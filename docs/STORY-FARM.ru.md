# Story Farm — автоматическая ферма образовательных роликов

> **Статус реализации (2026-11-18).** Реализованы: `tts/` (озвучка), `story-engine/` (сценарий по статье Википедии,
> проверка фактов, картинки Commons, сборка ролика, HTTP API, потоки), манифесты в `k3s/admin/`.
> Как отличается от плана ниже: состояние хранится в **MinIO, а не в БД** (схема `story_*` не нужна);
> рендер идёт **в самом story-engine на CPU (ffmpeg)**, а не в gpu-be, и **без универсального Timeline JSON**;
> ролик попадает в terex через обычный `POST /api/jobs` (режим `whole`, аккаунты, название и описание с атрибуцией),
> а не через отдельный endpoint в main-be. Потоки редактируются в панели (вкладка «Истории») и хранятся в MinIO;
> LLM выбирается во вкладке AI (scope `stories`).
> Эксплуатация и API: [`story-engine/README.md`](../story-engine/README.md). Остальное в этом документе — план.

Дата: 2026-11-18. Выделено из плана «Terex / Quedula — идеи 3 и 4» (2026-11-17).
Здесь только ферма (идея 3) и то, что нужно ей от Quedula. Creator Studio (идея 4) и биллинг Quedula
в этот документ не входят.

Статус: ниже — исходный план; что реализовано и чем реализация отличается, см. блок «Статус реализации» выше.

## Решения, принятые при выделении

| Вопрос | Решение |
|---|---|
| Характер потока | Образовательный, бесплатный, без монетизации → лицензии весов моделей **некоммерческие допустимы**, выбор по функционалу. Если появится монетизация, TTS придётся пересмотреть |
| TTS | **Silero v4/v5 ru** как основной (ударения/ё из коробки, SSML, быстро на CPU). XTTS-v2 / Chatterbox — только если понадобится клонирование голоса. Перед финальным выбором — слепое сравнение на 20 типовых фразах |
| Где запускать TTS | **Deployment `terex-tts` в k3s** (admin, предпочтительно на `ru-lt-inc`), на CPU: слот `nvidia.com/gpu` не занимает, SSH к ноде не нужен. Образ с запечёнными весами, манифест `k3s/admin/terex-tts.yaml`, код `terex/tts/`. Хостовый systemd (по образцу `whisper-host.yaml`) остаётся запасным вариантом |
| Монетизация | **Не будет** (образовательный проект, меценатство). Лицензии NC (Silero, XTTS) допустимы окончательно |
| Платформы сейчас | **Только YouTube Shorts**, у фермы 10+ YouTube-аккаунтов. TikTok через Quedula — параллельная работа, ферму не блокирует (п. 6) |
| Язык | Выбирается **в terex, на уровне потока** (`story_flows.language`, селектор в настройке потока); от языка зависят список дикторов, источники (Wikipedia ru/en), стоп-лист и промпты. Языки и дикторы Silero сверить при реализации |
| Ниши | Решаем, когда функционал будет готов. Проверку «хватает ли архива» делаем на тестовых темах в P0 и S2 |
| Whisper | Стоит `base` (`WHISPER_MODEL` в `terex-gpu-be-config`) — для таймингов и WER-проверки достаточно, на 6 ГБ влезает с запасом |
| Железо | GPU-нода: **GTX 1060 6 ГБ, 8 ГБ RAM** (Pascal: нет тензорных ядер, нет нормального fp16/bf16). Тяжёлые генеративные модели локально не тянет, обработка строго последовательная (п. 2.4) |
| gen_video | **Флаг, по умолчанию выключен** (п. 2.3). Провайдер только `api` с жёстким бюджетом: локально на этом железе не запускается. Без него визуал — фото, хроника, сток, карты |
| gen_image | Основной провайдер — **image API** (FLUX schnell и аналоги, ~$0.003–0.01 за картинку). Локальный SD 1.5 / SDXL-Turbo — резерв |
| Стоимость | Минимизировать: gen_video выкл., TTS (Silero) на CPU, gen_image через дешёвый API, дешёвые LLM на массовых стадиях |

## 1. Продукт

- **Поток (story flow)** = ниша + язык + голос + стиль + набор аккаунтов + расписание.
  Ниши: военные операции XX века, операции спецслужб, ограбления века, катастрофы, научные открытия,
  дипломатические кризисы, «этот день в истории».
- Формат: 45–90 с, 9:16, закадровый голос, крупные субтитры, архивные фото с Ken Burns, карты, сток,
  музыка с ducking.
- Режимы потока: `auto` (тема → публикация без человека, целевой) и `by_approve` (первые недели ниши).
- Выход: YouTube Shorts (официальный API, уже есть), TikTok — через Quedula Publishing API,
  Instagram Reels — позже.

## 2. Конвейер

Сервис **`story-engine`** (Go, CPU, устроен как `news-collector`: цикл раз в минуту, каждая стадия
работает от статуса в БД → перезапуск ничего не теряет). Рендер — в gpu-be.

```
topic_discovery → research → fact_sheet → script → fact_check → storyboard
  → asset_resolve → voiceover → align → render(gpu) → auto_qa → metadata → schedule → publish
  → analytics (24/72/168 ч) → обратная связь в topic scoring
```

### 2.1 Стадии

| # | Стадия | Вход → выход | Как |
|---|---|---|---|
| 1 | Topic discovery | ниша → `story_topics` с оценкой | Wikidata SPARQL (события по классам с датой), Wikipedia «этот день», Pageviews API, существующие YouTube flows (`ytflow`). Оценка: годовщина + pageviews + успех категории (бандит) − сходство с опубликованным (эмбеддинг ≥ 0,85 за 90 дней) |
| 2 | Research | тема → `story_sources` (5–15) | Wikipedia ru+en, её ссылки, 3–5 результатов веб-поиска; экстрактор из news-collector; дедуп SimHash |
| 3 | Fact sheet | источники → `story_facts[]` | LLM: `{id, claim, date, place, people[], numbers[], source_ids[], confidence}`; один источник + числа → `weak` |
| 4 | Script | факты + стиль → `story_scripts` | Хук ≤ 2 с → контекст → 3–5 поворотов → развязка → фраза-петля. Предложение = `{text, tts_text, fact_ids[], emotion, est_sec}`. `tts_text`: числа, даты, аббревиатуры словами в нужном падеже. 3–6 шаблонов хука на поток, выбор бандитом |
| 5 | Fact check | скрипт + источники → verdict на предложение | Отдельный вызов (другая модель/контекст): подтверждается ли цитатой. Не подтверждено → переписать 1 раз → иначе выкинуть. > 20 % выкинуто → тема `skipped` |
| 6 | Storyboard | скрипт → `story_scenes[]` | На предложение: `visual_type`, запросы ru/en, камера, оверлей (дата/место) |
| 7 | Asset resolve | сцены → `story_assets` | Источники — п. 2.2. Vision-проверка кандидатов (нет водяных знаков, анахронизмов, текста). Нет годного → следующий тип по приоритету |
| 8 | Voiceover | `tts_text` → аудио | Сервис `terex-tts` (п. 3), каждое предложение отдельным файлом |
| 9 | Align | аудио → тайминги | Whisper word timestamps; WER распознанного против `tts_text` > 15 % → перегенерация предложения (до 3 раз, затем другой диктор). Длительность сцены = предложение + паддинг; собирается Timeline JSON |
| 10 | Render | timeline → mp4 | `gpu.render_timeline`, профиль `final` |
| 11 | Auto-QA | mp4 → pass/fail | ffmpeg `blackdetect`, `silencedetect`, `freezedetect`, `ebur128` (−14 LUFS ± 1), длительность 30–90 с; vision по кадрам. Fail → на стадию-виновника, максимум 2 круга |
| 12 | Metadata | title/description/hashtags | Под каждую площадку (TikTok ≤ 2200, YouTube title ≤ 100), источники и атрибуция в описании YouTube, флаг AIGC |
| 13 | Schedule | → `publications` | Существующий календарь; равномерно в активные часы, дневной лимит на аккаунт |
| 14 | Publish | → post id/url | YouTube — текущий publisher и workflow-координатор (`docs/PUBLISHING.ru.md`), аккаунты из вкладки Accounts; TikTok — позже, адаптер `quedula` (п. 6) |
| 15 | Analytics | → метрики | YouTube — `stats-collector`; TikTok — Quedula `GET /v1/posts/{id}/stats` (нужен scope `video.list`); снимки 24/72/168 ч |

### 2.2 Источники визуала (по приоритету)

| `visual_type` | Источник | Цена |
|---|---|---|
| `archival_photo` | Wikimedia Commons (фильтр PD / CC-BY / CC-BY-SA, атрибуция сохраняется) | $0 |
| `archival_video` | Wikimedia Commons, **Internet Archive, NASA, Library of Congress, Europeana** (только PD/CC). В исходном плане Internet Archive и остальных не было, а для военной и исторической тематики это основной источник хроники | $0 |
| `stock_video` | Pexels / Pixabay (общие планы) | $0 |
| `map` | Свой рендер (тайлы OSM / Natural Earth, стиль канала, маркеры, анимированный зум); координаты от LLM | $0 |
| `text_card` | Дата, место, цитата | $0 |
| `gen_image` | Image API (FLUX schnell и аналоги через OpenRouter / Replicate / fal); резерв — локальный SD 1.5 / SDXL-Turbo (15–60 с на картинку на 1060, качество ниже). Затем Ken Burns | $0.003–0.01 (API) / $0 (локально) |
| `gen_video` | **Только по флагу** (п. 2.3) | см. п. 2.3 |

Риск: для редких тем архива может не хватить, и ролик получится однообразным слайд-шоу. Перед S2
проверить на 5–10 реальных темах доли `archival_*` и `gen_image`.

### 2.3 Флаг gen_video

Живёт в `story_flows.visual_policy` (jsonb), настраивается по потоку. Значение по умолчанию —
выключено, при выключенном флаге раскадровщик не имеет права выбирать `gen_video`.

```jsonc
"visual_policy": {
  "gen_video": {
    "enabled": false,          // главный флаг
    "provider": "api",         // только api: локально на GTX 1060 6 ГБ не запускается
    "max_scenes_per_video": 0, // жёсткий лимит вставок на ролик
    "max_cost_usd": 0.0,       // потолок на ролик (для api)
    "max_seconds_per_scene": 5,
    "mode": "i2v"              // i2v (картинка → видео) | t2v (текст → видео)
  },
  "gen_image": { "enabled": true, "provider": "api", "fallback": "local_sd" }
}
```

Правила:
- Флаг проверяется на двух уровнях: в промпте раскадровщика (тип просто не предлагается) и
  в валидаторе стадии 6 (сцены с `gen_video` при `enabled=false` заменяются на `gen_image` + Ken Burns).
- Исчерпан лимит сцен или бюджета ролика → оставшиеся сцены падают на `gen_image`.
- Провайдер переключается через `/admin/ai`, как LLM.
- Каждый вызов пишется в `llm_usage` (`kind=video`, `units` = секунды, `cost_usd`).
- Не прошёл auto-QA из-за артефактов генерации → сцена перегенерируется один раз, затем `gen_image`.

Локальный запуск **на текущем железе (GTX 1060 6 ГБ, 8 ГБ RAM) не рассматривается**: нет тензорных
ядер и нормального fp16/bf16, Wan 1.3B едва помещается даже в квантизации и идёт десятки минут на
5-секундный клип, 8 ГБ RAM не хватает для подкачки весов. Раздел ниже — справка на случай смены
железа (ориентиры, версии моделей на ноябрь 2026 сверить):
- **Открытые модели:** Wan 2.x (Alibaba, Apache 2.0), LTX-Video (Lightricks), CogVideoX, HunyuanVideo.
- **Режим i2v предпочтительнее t2v:** сначала FLUX даёт картинку, затем модель её оживляет. Контроль
  кадра лучше, а ресурсов нужно меньше, чем на t2v.
- **Железо:** Wan 1.3B / LTX-Video — от ~8–12 ГБ VRAM, 480p, минуты на 5-секундный клип.
  Wan 14B и HunyuanVideo — 24 ГБ и больше или квантизованные версии, заметно медленнее.
- **Как запускать:** ComfyUI в headless-режиме с HTTP API (workflow в JSON) либо `diffusers`
  в Python-сервисе; как и TTS — systemd на хосте, либо отдельный под со слотом GPU.
- Выход затем апскейлится / нормализуется до 1080×1920@30 общим кодом рендерера.
- Конкурирует за VRAM с рендером и whisper: запускать пакетно, заранее, не одновременно с рендером.

### 2.4 Ограничения железа (GTX 1060 6 ГБ, 8 ГБ RAM)

| Задача | Вердикт |
|---|---|
| Whisper | Модели `small` / `medium` влезают в 6 ГБ, `large` — нет. Проверить `WHISPER_MODEL` в gpu-be |
| NVENC-рендер | Pascal поддерживает NVENC (H.264 / HEVC), рендер работает |
| Silero TTS | На CPU, без проблем |
| gen_image локально | SD 1.5 / SDXL-Turbo влезают; FLUX даже в GGUF на границе по VRAM и RAM — используем API |
| gen_video локально | Не подходит (см. п. 2.3) |

**8 ГБ RAM — главное ограничение.** Whisper, ffmpeg-рендер, Silero и генерация картинок
одновременно не помещаются:
- `WORKERS_PER_MODULE=1`, стадии идут строго по очереди;
- озвучку и картинки (API) story-engine готовит заранее, за часы до слота публикации, не параллельно с рендером;
- рендер и whisper не запускать одновременно;
- уточнить: 8 ГБ — это вся нода или остаток после k3s и прочих подов (если нода общая, свободной памяти меньше).

## 3. Озвучка (`terex-tts`)

- **Реализовано** в `terex/tts/` (Python, FastAPI + Silero v4 ru, CPU): `POST /synthesize
  {text, voice, sample_rate, rate, seed} → audio/wav`, `GET /voices`, `/health`, `/metrics`
  (Prometheus). Длинный текст режется на предложения на стороне сервиса и склеивается паузами.
  Дикторы: aidar, baya, eugene, kseniya, xenia. Скорость — через SSML `rate`. Проверено локально:
  ~6 с аудио за ~1,3 с на CPU, загрузка модели ~1 с, веса 40 МБ.
- Деплой: Deployment `terex-tts` (`k3s/admin/terex-tts.yaml`, 1 реплика, 1 воркер, лимит 1 ГБ RAM),
  образ собирает CI (`build-tts`), модель запечена в образ. Не запускать как CLI на каждый вызов:
  загрузка модели дольше генерации.
- Silero: дикторы aidar, eugene, baya, kseniya, xenia; SSML для пауз и скорости. Разные потоки
  различаются диктором и темпом. Клонирования нет — если понадобится, добавить XTTS-v2 или Chatterbox
  вторым провайдером за тем же интерфейсом.
- Подготовка текста важнее выбора модели: числа и даты словами в нужном падеже, аббревиатуры
  раскрыты, ударения в редких именах — это делает стадия Script (`tts_text`).
- Контроль качества: WER-проверка на стадии Align (п. 2.1), проверка длительности и клиппинга.
- Интерфейс `TTS.Synthesize(text, voice, opts) → audio` в `proto/genai`; Piper (`butler/piper.yaml`) —
  для черновиков.

## 4. Общая база (что берём из terex)

| Блок | Где |
|---|---|
| Сбор, очистка, дедуп, эмбеддинги, кластеризация | `news-collector/internal/service/{ingest,cluster,generate}.go` |
| LLM-переключатель, учёт стоимости | `proto/llmctl`, `llm_settings`, `llm_usage`, `/admin/ai` |
| Стоковые Pexels/Pixabay | news-collector, секреты `terex-news-pexels/pixabay` |
| Whisper + ASS-субтитры | gpu-be `preproc`, `candidate`, `renderer` |
| ffmpeg-клиент (нормализация сегмента, concat) | `gpu-be/internal/repository/ffmpeg/assembly.go` — только низкоуровневые вызовы. **Сам `renderer/assembly.go` не годится как основа:** он заточен под Twitch-компиляции (профиль `landscape_1080p30`, источники только `imports/verified/` с проверкой sha256, ≥3 элементов, заставки с именем канала, Twitch-поля). Фото, Ken Burns (`zoompan`) и `xfade` в gpu-be отсутствуют целиком — это новый код |
| Workflow-координатор, outbox, publish workers | `proto/workflow`, `publishworker`, `docs/PUBLISHING.ru.md` |
| Публикация YouTube | main-be + gpu-be publisher |
| Статистика YouTube | `stats-collector` |
| Наблюдаемость | Tempo / Loki / Grafana, trace на задание |

### 4.1 Timeline JSON и рендерер

Ферма и (позже) Studio производят одно — описание ролика. Поэтому делаем один формат и один
рендерер в gpu-be, новый модуль `gpu-be/internal/service/timeline`.

Формат (кратко): `version`, `canvas {w,h,fps}`, `duration`, `tracks[]` (`video`, `overlay`, `voice`,
`music`, `captions`), `meta {title, description, hashtags, aigc, sources[]}`. Полный пример
структуры — в исходном плане.

Правила:
- Времена в секундах, `asset_id` → строка таблицы `assets`.
- Версионируется, хранится в БД jsonb + история ревизий.
- Валидатор (по аналогии с `ResolvePicks`): ассеты существуют, `in+dur` ≤ длительности, нет дыр на
  видеодорожке, длительность в рамках платформы.
- Правки — JSON Patch (RFC 6902).

Рендер: материализация ассетов из MinIO (кэш по sha) → нормализация item в сегмент 1080×1920@30
(видео — trim/scale/crop, фото — `zoompan`, текст/карта — PNG) → concat + `xfade` →
оверлеи (`overlay` + `enable='between(t,a,b)'`, тексты — заранее отрисованные PNG) →
аудио (голос + музыка с `sidechaincompress`, `loudnorm` −14 LUFS) → ASS-субтитры → NVENC
(профили `preview` 540×960 и `final` 1080×1920) → кэш сегментов по хэшу item.

Очереди: `gpu.render_timeline` → `main.timeline_rendered`, через workflow-координатор с fencing-токеном.

### 4.2 Провайдер-абстракции (`proto/genai`)

| Интерфейс | Провайдеры |
|---|---|
| `TTS` | `terex-tts` (Silero), Piper (черновики), платный API (резерв) |
| `ImageGen` | локальный FLUX.1 [schnell], image-API через OpenRouter |
| `VideoGen` | локальный ComfyUI/diffusers, API (Veo / Kling / Runway / Seedance) — только по флагу |
| `Vision` | Claude vision |
| `Music` | своя royalty-free библиотека в MinIO с тегами |

Каждый вызов пишет строку в `llm_usage` (`kind = llm|tts|image|video`, `units`, `cost_usd`).
На поток и ролик — жёсткий бюджет.

## 5. Модель данных

Схема `story` в БД `main`, миграции 026+.

```sql
story_flows      (id, name, niche, language, voice_id, style jsonb, hook_templates jsonb,
                  visual_policy jsonb,         -- в т.ч. флаг gen_video (п. 2.3)
                  budget_usd_per_video numeric, daily_limit int, mode text, -- auto|by_approve
                  stoplist jsonb, accounts jsonb, schedule jsonb, enabled bool)
story_topics     (id, flow_id, title, wikidata_id, wiki_url, event_date, score numeric,
                  score_parts jsonb, embedding vector, status text)  -- new|picked|skipped|used
stories          (id, flow_id, topic_id, status text, stage text, fail_stage text, fail_reason text,
                  cost_usd numeric, trace text, timeline jsonb, render_ref jsonb, created_at, ...)
story_sources    (id, story_id, url, title, lang, text, simhash bigint)
story_facts      (id, story_id, claim, data jsonb, source_ids int[], confidence text)
story_sentences  (id, story_id, idx, text, fact_ids int[], check_status text, check_quote text,
                  emotion text, audio_ref jsonb, t_start, t_end)
story_scenes     (id, story_id, sentence_id, visual_type, queries jsonb, gen_prompt text,
                  motion jsonb, overlay jsonb, asset_id int)
assets           (id, owner, kind, bucket, object, mime, w, h, duration, sha256,
                  origin text,   -- commons|archive|nasa|pexels|pixabay|gen_image|gen_video|tts|map
                  license text, attribution text, source_url text, meta jsonb)
story_metrics    (story_id, publication_id, at_hours int, views, likes, comments, shares,
                  avg_watch_sec, completion numeric)
story_arms       (flow_id, dimension text, value text, alpha numeric, beta numeric) -- бандит
```

Публикации — существующие `publications` (clip × account) + ссылка на `story_id`.

## 5a. Публикация YouTube — ограничения, которые надо учесть сразу

Из `docs/PUBLISHING.ru.md` и `docs/YOUTUBE-FLOWS.ru.md`:
- **Квота Google.** `videos.insert` стоит ~1600 единиц, базовая квота проекта — 10 000 в сутки, часть
  уходит на чтение и статистику (`YT_QUOTA_RESERVE_*`). На одном Google-проекте это порядка 3–6 загрузок
  в сутки на все аккаунты вместе. При 10+ аккаунтах и 3 роликах в день на поток это **упирается в квоту**:
  нужно запросить увеличение квоты у Google или разнести аккаунты по нескольким Cloud-проектам.
- **Аудит проекта.** Загрузки из неаудированного API-проекта Google может принудительно делать `private`.
  **Факт на 2026-11-18:** аудит проект terex не прошёл, но ролики выходят публично, потому что аккаунты
  подключены как тестировщики OAuth (consent screen в режиме Testing). Это работает, но хрупко:
  - в Testing refresh token живёт недолго (в `docs/PUBLISHING.ru.md` это отмечено), `invalid_grant`
    блокирует публикации аккаунта до переподключения, при 10+ аккаунтах переподключения будут регулярными;
  - число тестировщиков ограничено (100), каждый канал нужно добавлять вручную;
  - Google может в любой момент начать принудительно ставить `private` — результат ролика
    нужно сверять через API (terex это уже делает), а ферма должна алертить на `private`-выпуск.
  Поэтому: в story-engine учесть отказ по `invalid_grant` как «аккаунт на паузу + алерт», а подачу
  на аудит / публикацию consent screen держать в бэклоге как средство снять оба ограничения.
- Рендер и загрузка идут через существующий координатор; ферма создаёт `publications` как обычный клип.
- story-engine планирует слоты с учётом остатка `yt_quota` (`GET /api/youtube/quota`), а не вслепую.

## 6. Публикация TikTok через Quedula (параллельная работа, не блокирует ферму)

Пока ферма работает только с YouTube. Этот раздел описывает отдельный трек, который подключится позже.

Quedula превращается в сервис публикации по API (аналог Upload-Post). Ферма — первый клиент:
служебный пользователь `terex-farm`, тариф `Internal`. `terex-tiktok-uploader` (браузерная сессия)
выводится из эксплуатации.

В terex:
- `QUEDULA_API_KEY` — в Infisical (`k3s/admin/terex-quedula-infisical.yml`), базовый URL внутренний
  `http://naeb-be.admin.svc:8000/v1`.
- Провайдер `quedula` по схеме расширения из `docs/PUBLISHING.ru.md`; в `accounts` поле
  `quedula_account_id`.
- Публикация = `POST /v1/posts` с `Idempotency-Key = publications.id`, `video_url` = presigned GET
  MinIO terex (внутренний адрес в allowlist импорта Quedula).
- Статусы: вебхук `POST /api/integrations/quedula/webhook` (проверка подписи) + поллинг
  `GET /v1/posts/{id}` раз в 5 мин как резерв. `unconfirmed` в Quedula → «Результат неизвестен»
  в terex, без автоповтора.
- Планировщик фермы берёт остаток квоты из `GET /v1/limits`, слоты в неё укладываются.
- Вкладка Accounts: «Синхронизировать с Quedula» вместо кода подключения и расширения; компоненты
  TikTokUploader (`terex-tiktok-uploader*`, `terex-tiktok-proxy`, `terex-tiktok-roboflow`,
  network policy и rabbit-init в k3s) убрать.

Что нужно на стороне Quedula (отдельный план): `api_keys`, `/v1/accounts`, `/v1/media`, `/v1/posts`,
идемпотентность, `/v1/limits`, вебхуки, `/v1/posts/{id}/stats`, `naeb-worker`, scope `video.list`.
Критический путь — **аудит TikTok**: до одобрения публиковать можно только `SELF_ONLY`.
YouTube-часть фермы от аудита не зависит.

## 7. Сервисы и деплой

- `story-engine` — образ `terex-story-engine`, namespace `admin`, CPU, как `terex-news-collector.yaml`;
  секреты через Infisical CR (`terex-story-engine-infisical.yml`).
- `terex-tts` — systemd на хосте (п. 3).
- gpu-be — модуль `timeline` + воркер на `gpu.render_timeline` (`WORKERS_PER_MODULE`).
- main-be — прокси `/api/story/*` → story-engine (как `/api/news/*` с bearer-токеном).
- Grafana: дашборд `terex-story-engine` (ролики/день по стадиям, отказы по стадиям, стоимость ролика,
  доля fact-check и QA-отказов, просмотры 72 ч по потокам). Метрики `/metrics` как у news-collector.

## 8. Панель `/admin/stories`

| Страница | Содержимое |
|---|---|
| Потоки | список, вкл/выкл, ролики сегодня/лимит, бюджет потрачен, медианные просмотры 72 ч |
| Настройка потока | ниша, язык, диктор (с прослушкой), стиль, шаблоны хуков, **политика визуала (флаг gen_video, лимиты)**, стоп-лист, аккаунты, расписание, бюджет |
| Темы | очередь с оценкой и её составляющими, «взять сейчас», «запретить» |
| Ролики | статус по стадиям, стоимость, trace, причина отказа |
| Карточка ролика | факты с источниками, скрипт с отметками fact-check, раскадровка с ассетами (замена, перегенерация), превью, метаданные, публикации и метрики |
| Календарь | существующий `/admin/calendar`, фильтр по потоку |

## 9. Самообучение

- Бандит (Thompson sampling) по категории темы, шаблону хука, диктору, длине (45/60/90), стилю
  субтитров (и доле gen_video, если флаг включён). Награда — нормированные просмотры 72 ч и completion
  относительно медианы аккаунта.
- Еженедельный отчёт LLM: топ и антитоп роликов, общее у топа, предложения правок стиля.
- Повтор успешных тем: «часть 2», другой взгляд, перевод на другой язык и аккаунт.

## 10. Эксплуатация

- **Аккаунты:** 1 ниша = 2–5 аккаунтов на площадку; TikTok подключается через OAuth в Quedula, список —
  `GET /v1/accounts`. Прокси и браузерные профили не нужны.
- **Прогрев:** вернуть warmup jobs (были в Python-версии): 7–14 дней по 1 ролику, затем до лимита.
- **Уникальность между аккаунтами:** одна тема на разных аккаунтах — другой диктор, хук, порядок сцен
  и ассеты (хэш-сравнение кадров).
- **Мониторинг банов:** просмотры < 10 % медианы на 3 роликах подряд, ошибки Quedula
  `account_reauth_required` / `can_post=false` (`spam_risk_*`) / `limit_exceeded` → пауза
  потока или аккаунта + алерт в Telegram (по образцу `terex-youtube-auth-alert`).
- **Лимиты:** дневной лимит потока не больше лимита аккаунта в Quedula.
- **Метки:** AIGC / «синтетический контент» ставить всегда.
- **Стоп-листы:** графическое насилие крупным планом, символика экстремистских организаций без
  контекста, текущие военные действия и всё, что попадает под законы о «фейках» в юрисдикции
  компании → тема `skipped` на стадии 1; кадры проверяются в auto-QA.
- **Права на ассеты:** только PD/CC с атрибуцией (в описании YouTube), сток с лицензией,
  сгенерированное; музыка — своя royalty-free библиотека. Атрибуция хранится в `assets`.

## 11. Экономика ролика 60 с (ориентиры, сверить с прайсами)

| Статья | Режим «дёшево» (по умолчанию) | С включённым gen_video через API |
|---|---|---|
| LLM (дешёвые модели на массовых стадиях, дорогая — на script и fact check; prompt caching источников; 1–2 кандидата на vision, 4 кадра в QA) | $0.05–0.3 | $0.05–0.3 |
| TTS (Silero на хосте) | $0 | $0 |
| Commons / Archive / NASA / Pexels / Pixabay / карты | $0 | $0 |
| gen_image через API (3–5 шт.) | $0.01–0.05 | $0.01–0.05 |
| gen_video | **выкл.** | $0–3 (только API) |
| Рендер NVENC | ~$0 | ~$0 |
| **Итого** | **$0.06–0.35** | **до $3–4** |

Пропускная способность на GTX 1060 ниже, чем у современной карты: рендер NVENC и whisper идут
последовательно, так что реалистично десятки роликов в сутки, а не сотни (замерить в S1–S2).
Для планируемых 3 роликов в день на поток этого достаточно; узкое место — лимиты публикаций на аккаунт.

## 12. Этапы

| Этап | Срок | Содержимое | Критерий готовности |
|---|---|---|---|
| P0 | 1–2 нед | **Тонкий прототип**, один тип ролика от начала до конца. Вход — тема, заданная вручную. Стадии 2–9 упрощённо: Wikipedia → факты → скрипт с `tts_text` → fact-check → Commons-фото → Silero (`terex-tts` на хосте) → Whisper `base` (тайминги и WER) → сборка **новым минимальным ffmpeg-модулем** в gpu-be (фото → `zoompan` Ken Burns → concat → голос + музыка → ASS-субтитры → NVENC 1080×1920; существующий `renderer/assembly.go` — Twitch-специфичный и не подходит, переиспользуется только низкоуровневый ffmpeg-клиент) → публикация через текущий YouTube-путь (сначала private/unlisted). Ручной запуск (endpoint story-engine), без панели и без универсального Timeline JSON: вход модуля — простой список «кадр + длительность + текст» | 5 роликов на разных темах выглядят приемлемо; понятна стоимость и время на 1060; решено, нужен ли универсальный Timeline |
| S0 | 1 нед | Timeline JSON v1 + валидатор, `assets`, провайдер-интерфейсы, расширение `llm_usage`, флаг `visual_policy` — **после P0**, если прототип показал, что это нужно | схема и тесты валидатора в `proto` |
| S1 | 2–3 нед | Timeline renderer в gpu-be: фото + Ken Burns, видео, xfade, текст-оверлеи, голос + музыка + ducking, ASS-караоке, NVENC, кэш сегментов | ролик из ручного JSON рендерится < 2 мин, −14 LUFS |
| S2 | 2–3 нед | story-engine: стадии 2–9 по расписанию; Commons + Archive + Pexels; `tts_text`, WER-проверка; селектор языка потока; панель «Ролики» и «Карточка». Проверка достаточности архива на реальных темах выбранных ниш | 10 роликов подряд без ручной правки проходят auto-QA |
| S3 | 1–2 нед | Topic discovery, auto-QA, metadata, слоты с учётом квоты YouTube, режим `auto` (в первые недели ниши — `by_approve` с выборочной проверкой каждого пятого ролика) | 1 поток публикует 3 ролика в день неделю без вмешательства |
| S4 | 2 нед | Бандит по метрикам YouTube (`stats-collector`), карты, gen_image, бан/страйк-мониторинг | 3 ниши × несколько аккаунтов, дашборд стоимость/просмотры |
| S5 | далее | Мультиязычность, серии «часть 2», автоулучшение стиля; TikTok через Quedula, когда он будет готов | — |

TikTok (адаптер `quedula`, аудит, Quedula Q0–Q4) — параллельный трек и в этих этапах не участвует.
Критический путь YouTube-части: квота и аудит Google API-проекта (п. 5a).

## 13. Открытые вопросы

1. ~~Целевые языки~~ — выбирается на уровне потока в terex (`story_flows.language`).
2. Бюджет на ролик (в режиме «дёшево» — до $0.3).
3. ~~Модель и объём VRAM~~ — GTX 1060 6 ГБ, 8 ГБ RAM: локальные FLUX и gen_video исключены, обработка
   последовательная (п. 2.4). Остаётся уточнить: 8 ГБ RAM — вся нода или остаток после k3s; какая
   модель whisper стоит.
4. ~~Число TikTok-аккаунтов~~ и ~~аудит TikTok~~ — TikTok вынесен в параллельный трек, ферму не блокирует.
5. ~~Статус аудита~~ — не пройден, ролики публичные через тестировщиков OAuth (п. 5a). **Остаётся:
   реальная квота проекта в сутки** и сколько Cloud-проектов используется при 10+ аккаунтах —
   проверить в Cloud Console.
6. Хватает ли архивного материала в выбранных нишах (ниши выбираем после готовности функционала; проверка в P0 и S2).
7. ~~Монетизация~~ — не планируется, лицензии NC допустимы.
