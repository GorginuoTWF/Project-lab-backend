# План на оставшиеся пять экранов

Только план, без кода — по инструкции. Экран `auth` уже подключён к реальному бэкенду
(`feature/real-auth`, этапы 4–5). `core/lane-workspace.store.ts` пока целиком на
`localStorage` и питает все пять оставшихся страниц (`lane-builder`, `lane-editor`,
`all-lanes`, `analysis`, `lane-overview`) — вот что нужно построить на Go/Postgres, чтобы
его вообще стало возможным подключить, по фактической модели данных из
`Project-lab-frontend/src/app/core/models.ts`.

## 1. Таблицы Postgres

По реальным интерфейсам `LaneVariant`, `LaneStop`, `ReportRow`, `LaneGroup`/`CustomGroup`,
`RouteConfig`, `PlanItem` (не по донор-модели — она устроена иначе, см.
`docs/PORTING_SPEC.md`, если нужно сравнение).

```sql
CREATE TABLE lanes (
  id TEXT PRIMARY KEY,               -- сохраняет текущую схему id ("main", "lane-2", "custom-<ts>")
  owner_id INTEGER REFERENCES users(id),  -- NULL для встроенных демо-лейнов (см. п.4)
  label TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '',
  shipment_id TEXT NOT NULL DEFAULT '',
  score TEXT NOT NULL DEFAULT '',
  duration TEXT NOT NULL DEFAULT '',
  tone TEXT NOT NULL DEFAULT 'neutral' CHECK (tone IN ('positive','warning','negative','neutral')),
  summary TEXT NOT NULL DEFAULT '',
  is_custom BOOLEAN NOT NULL DEFAULT false,
  group_id TEXT REFERENCES lane_groups(id),
  priority TEXT,
  lane_status TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE lane_stops (
  id SERIAL PRIMARY KEY,             -- LaneStop.id сейчас число, генерируемое на клиенте — на бэке проще выдавать самому
  lane_id TEXT NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
  position INTEGER NOT NULL,         -- заменяет позиционную семантику массива stops[]
  code TEXT, name TEXT, location TEXT, type TEXT, temperature TEXT,
  compliance_status TEXT, risk_tag TEXT,
  risk_tone TEXT NOT NULL DEFAULT 'neutral' CHECK (risk_tone IN ('positive','warning','negative','neutral')),
  lead_time TEXT, lane_label TEXT, facility TEXT, summary TEXT,
  reliability TEXT,                  -- необязательное поле в LaneStop
  alert_note TEXT,                   -- необязательное поле в LaneStop
  UNIQUE (lane_id, position)
);

CREATE TABLE plan_items (             -- LaneStop.planItems: PlanItem[]
  id SERIAL PRIMARY KEY,
  lane_stop_id INTEGER NOT NULL REFERENCES lane_stops(id) ON DELETE CASCADE,
  position INTEGER NOT NULL,
  label TEXT NOT NULL, detail TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT '',
  tone TEXT NOT NULL DEFAULT 'neutral' CHECK (tone IN ('positive','warning','negative','neutral'))
);

CREATE TABLE lane_groups (            -- LaneGroup / CustomGroup
  id TEXT PRIMARY KEY,
  owner_id INTEGER REFERENCES users(id),  -- NULL для встроенных групп
  label TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  primary_route_id TEXT REFERENCES lanes(id),
  origin TEXT NOT NULL DEFAULT '',
  destination TEXT NOT NULL DEFAULT ''
);

CREATE TABLE lane_group_alternatives ( -- LaneGroup.alternativeRouteIds: string[]
  group_id TEXT NOT NULL REFERENCES lane_groups(id) ON DELETE CASCADE,
  lane_id TEXT NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
  PRIMARY KEY (group_id, lane_id)
);

CREATE TABLE report_rows (            -- ReportRow — "risk scenario" отчёты, не lifecycle-статус лейна
  id SERIAL PRIMARY KEY,
  owner_id INTEGER NOT NULL REFERENCES users(id),
  name TEXT NOT NULL,
  owner_label TEXT NOT NULL,          -- ReportRow.owner сейчас свободная строка ("кто владелец сценария"),
                                       -- не совпадает с owner_id; решить, объединять их или оставить оба —
                                       -- см. открытый вопрос в п.5
  status TEXT NOT NULL DEFAULT 'Draft',
  variance TEXT NOT NULL DEFAULT 'Low',
  variance_tone TEXT NOT NULL DEFAULT 'neutral' CHECK (variance_tone IN ('positive','warning','negative','neutral')),
  updated_on DATE NOT NULL DEFAULT CURRENT_DATE
);

CREATE TABLE route_configs (          -- RouteConfig — один активный черновик маршрута на пользователя
  user_id INTEGER PRIMARY KEY REFERENCES users(id),
  origin_location TEXT NOT NULL DEFAULT '',
  origin_site TEXT NOT NULL DEFAULT '',
  destination_location TEXT NOT NULL DEFAULT '',
  destination_site TEXT NOT NULL DEFAULT '',
  temperature TEXT NOT NULL DEFAULT '',
  service_level TEXT NOT NULL DEFAULT ''
);
```

Открытый вопрос по типам id: `lanes.id`/`lane_groups.id` сейчас `TEXT`, чтобы не ломать
существующую клиентскую схему id (`"main"`, `"custom-1234567890"`). Это отход от обычной
практики (`SERIAL`), но замена на числовые id потребует также переписать все места
фронтенда, которые сравнивают/хранят id как строку (их много — `LaneVariantId` используется
по всему `lane-workspace.store.ts`). Дешевле оставить `TEXT` и явно об этом написать, чем
тихо сделать типовую замену, которая незаметно что-то сломает.

## 2. Эндпоинты

| Метод | Путь | Роль | Изоляция |
|---|---|---|---|
| `GET` | `/api/lanes` | авторизован | только свои (`owner_id`) + встроенные демо (`owner_id IS NULL`) |
| `POST` | `/api/lanes` | авторизован | `owner_id` = вызывающий |
| `GET`/`PUT`/`DELETE` | `/api/lanes/{id}` | авторизован | владелец, либо демо-лейн (тогда `PUT`/`DELETE` запрещены — демо read-only) |
| `POST`/`PUT`/`DELETE` | `/api/lanes/{id}/stops`, `/api/lanes/{id}/stops/{stopId}` | владелец лейна | через владение родительским лейном |
| `GET` | `/api/lane-groups` | авторизован | свои + встроенные |
| `POST`/`PUT`/`DELETE` | `/api/lane-groups`, `/api/lane-groups/{id}` | владелец | — |
| `GET`/`POST`/`PUT`/`DELETE` | `/api/reports`, `/api/reports/{id}` | владелец | `owner_id` |
| `GET`/`PUT` | `/api/route-config` | авторизован | свой (`user_id` = текущий, upsert) |

## 3. Держать всё в одном `main.go` или резать на пакеты

**Резать.** Число строк в этом абзаце устаревало уже дважды с момента написания — на момент
раунда 4 `main.go` составляет 1117 строк (`wc -l main.go`), и с тех пор бОльшая часть новых
сущностей (`companies.go`, `lane_assessments.go`, `remediation.go`, `expiring.go`,
`assessment_diff.go` и другие) уже вынесена в отдельные файлы пакета `main` — вывод раздела
("резать") оказался верным и был применён явочным порядком, хотя сам план ниже (разбиение на
поддиректории `internal/db/` и т.д.) реализован не был. Смотреть на реальный листинг файлов
репозитория, а не на эту цифру.

- `internal/db/` — подключение, `.env`, миграции (вместо текущего `CREATE TABLE IF NOT
  EXISTS` — пронумерованные `.sql`-файлы, раз уж придётся трогать схему всё равно);
- `internal/auth/` — то, что уже есть в `main.go` (JWT, bcrypt, register/login/me);
- `internal/lanes/` — lanes + lane_stops + plan_items;
- `internal/groups/` — lane_groups + alternatives;
- `internal/reports/` — report_rows;
- `internal/routeconfig/` — route_configs;
- `main.go` — только сборка роутера, middleware, запуск сервера.

## 4. Что произойдёт с `demo-data.ts` (527 строк)

Сейчас это единственный источник контента до того, как пользователь создаст что-то своё —
без него первое впечатление от продукта будет пустым экраном. Два варианта, решение не
принимаю:

- **Засеять в Postgres** — одноразовый seed-скрипт превращает `demo-data.ts` в
  `INSERT`-ы с `owner_id IS NULL` (демо-лейны видны всем, но не редактируемы). Плюс: одна
  и та же демонстрация для всех, работает как раньше сразу после регистрации. Минус: нужно
  вручную синхронизировать два представления одних и тех же данных (TS-файл и SQL-seed),
    пока кто-то не сделает `demo-data.ts` источником самого seed-скрипта (генерация SQL из
  TS при сборке).
- **Оставить чисто фронтендовым fallback-ом** — показывать `demo-data.ts` только пока
  `GET /api/lanes` не вернул ни одной реальной записи (пустой список у нового пользователя),
  без обращения к бэкенду вообще. Плюс: не трогает бэкенд, минимальные изменения. Минус: демо
  и реальные данные визуально неотличимы (та же проблема, что audit нашёл в донор-проекте —
  см. `docs/PORTING_SPEC.md`, п. 3.3, о недопустимости брать это без исправления) — нужен явный
  визуальный маркер "demo", если выбран этот путь.

## 5. Другие открытые вопросы, которые всплыли при проектировании

- `ReportRow.owner` (свободная строка "кто отвечает за сценарий") и `owner_id` (кто реально
  создал запись в БД) — это два разных понятия в текущей модели `models.ts`. Объединять их
  нельзя не подумав: `owner` может быть именем человека, не обязательно пользователем системы
  (например, внешний контакт). Оставить оба поля.
- `lanes.tone`, `lane_stops.risk_tone`, `plan_items.tone`, `report_rows.variance_tone` —
  сейчас вычисляются на клиенте (`inferRiskTone`, `inferVarianceTone` в `lane-format.util.ts`)
  из других полей (`riskTag`, `variance`). Решить, остаётся ли это вычисление клиентским
  (бэкенд просто хранит присланное значение) или переезжает на сервер как источник истины —
  разные ответы по-разному защищают от рассинхронизации между `riskTag` и `riskTone`, если
  бэкенд их не сверяет.

## 6. Честная оценка объёма

| Блок | Дни |
|---|---|
| Схема Postgres + миграции (таблицы из п.1) | 0.5 |
| Резка `main.go` на пакеты (п.3) | 0.5 |
| Go: CRUD `lanes` + `lane_stops` + `plan_items`, владение | 2 |
| Go: CRUD `lane_groups` + alternatives | 1 |
| Go: CRUD `report_rows` | 0.5 |
| Go: `route_configs` (upsert) | 0.5 |
| Решение по `demo-data.ts` (п.4) — засев или fallback | 0.5 |
| Frontend: `lane-workspace.store.ts` — HTTP вместо localStorage (см. также `PORTING_SPEC.md`, Вариант 2) | 3 |
| Frontend: адаптация 5 экранов под async/loading/error | 3 (по 0.5–0.7 на экран) |
| Сквозное тестирование + правки по итогам | 1 |
| **Итого** | **~13 человеко-дней** |

Не реализовано, не начато. Это только план.
