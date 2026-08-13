# Спецификация переноса домена из `s6v41k/4VISO` в Project-lab

Источник: `C:\Users\knile\OneDrive\Web Fundamentals\_reference\4VISO-main\backend` (read-only,
только бэкенд — фронтенд донора не рассматривается, по независимому аудиту
`4VISO-main/docs/AUDIT_REPORT.md` он в основном статические JSON и моки). Это описание
поведения своими словами, без фрагментов кода донора; ссылки `файл:строка` — только как
координаты для возврата к первоисточнику.

---

## Шаг 2. Доменная модель донора

### 2.1 User

**Назначение:** учётная запись — единственная сущность с реальной, работающей серверной
аутентификацией (JWT + bcrypt) во всём донор-проекте.

| Поле | Тип | Обязательность | Дефолт | Ограничения |
|---|---|---|---|---|
| `company_id` | ссылка на Company | нет | `null` | — |
| `name` | строка | да | — | обрезка пробелов |
| `email` | строка | да | — | unique, lowercase, обрезка |
| `password_hash` | строка | да | — | bcrypt-хеш, не возвращается клиенту |
| `role` | перечисление | нет | `"user"` | одно из: `user`, `pharma_company`, `logistics_provider`, `auditor_qa`, `admin` |
| `email_verified` | булево | нет | `false` | — |
| `verification_token` | строка | нет | `null` | не возвращается клиенту |
| `reset_token` / `reset_token_expires` | строка / дата | нет | `null` | не возвращаются клиенту |

Связи: `User.company_id → Company` (многие-к-одной, необязательная). `Lane.owner → User`
(обязательная).

*(`backend/models/User.js`)*

### 2.2 Company

**Назначение:** справочник компаний-участников цепочки поставок (перевозчики, склады,
производители) — по факту это **общий каталог**, а не персональные данные пользователя: в
схеме нет поля владельца, и после аудита мутирующие операции (создание/изменение) в донор-коде
были ограничены только ролью `admin` — именно потому, что до этого исправления **любой**
авторизованный пользователь мог читать и менять чужие записи (см. п. 5.2 `AUDIT_REPORT.md`,
подтверждено вживую).

| Поле | Тип | Обязательность | Дефолт | Ограничения |
|---|---|---|---|---|
| `name` | строка | да | — | обрезка |
| `email` | строка | нет | `null` | unique + sparse индекс, lowercase |
| `location` | строка | нет | `""` | — |
| `contact` | строка | нет | `""` | — |

Связи: обратная от `User.company_id`; ни на что напрямую не ссылается.

*(`backend/models/Company.js`)*

### 2.3 Product

**Назначение:** каталог фармацевтических продуктов с температурным профилем перевозки.
Тоже общий каталог, без владельца.

| Поле | Тип | Обязательность | Дефолт | Ограничения |
|---|---|---|---|---|
| `name` | строка | да | — | непусто после обрезки |
| `pharma_type` | строка | да | — | непусто после обрезки |
| `temp_min` | число | да | — | конечное число (`Number.isFinite`) |
| `temp_max` | число | да | — | конечное число; **`temp_min` не может быть больше `temp_max`** |
| `specifications` | строка | нет | `""` | — |

Связи: многие-ко-многим с Certification через join-сущность ProductCertification.

*(`backend/routes/products.js:84-135`, валидация `validateProductPayload`)*

### 2.4 Certification

**Назначение:** справочник стандартов сертификации (GDP, ISO 9001 и т.п.). Общий каталог.

| Поле | Тип | Обязательность | Дефолт | Ограничения |
|---|---|---|---|---|
| `code` | строка | да | — | unique, нормализуется в UPPERCASE |
| `name` | строка | да | — | непусто |
| `description` | строка | нет | `""` | — |

Есть отдельный admin-only эндпоинт массового upsert-а 4 стандартных значений
(`GDP`, `ISO9001`, `ISO13485`, `ISO28000`) — `POST /certifications/seed-defaults`.

*(`backend/models/Certification.js`, `backend/routes/certifications.js:19-76`)*

### 2.5 ProductCertification (join-сущность)

**Назначение:** связь многие-ко-многим Product↔Certification.

| Поле | Тип | Обязательность |
|---|---|---|
| `product_id` | ссылка на Product | да |
| `certification_id` | ссылка на Certification | да |

Уникальный составной индекс `(product_id, certification_id)` — пара не может повторяться.
При обновлении списка сертификатов продукта старые связи полностью удаляются и создаются
заново (`syncProductCertifications`), а не патчатся точечно.

*(`backend/models/ProductCertification.js`, `backend/routes/products.js:54-68`)*

### 2.6 Lane — центральная сущность

**Назначение:** конкретный логистический маршрут поставки, с узлами перевозки, риск-профилем
и жизненным циклом согласования.

| Поле | Тип | Обязательность | Дефолт | Ограничения |
|---|---|---|---|---|
| `owner` | ссылка на User | да | — | **единственная сущность донора с реальной изоляцией по владельцу** |
| `status` | перечисление | нет | `"draft"` | `draft` \| `pending` \| `active` \| `live` \| `archived` — но `active` **недостижим**: ни один route его не устанавливает, и он отсутствует в списке допустимых значений фильтра `GET /lanes?status=` |
| `origin` / `destination` | вложенный объект | нет | — | `{ city, country, code, company }` — все строки, ничего не обязательно |
| `cargoProfile` | вложенный объект | нет | — | `productType, weight, dimensions, tempRange, tempBlock, specialHandling, packagingRequirements` — все необязательные строки/число |
| `nodes` | массив вложенных объектов | нет | `[]` | см. ниже |
| `riskLevel` | перечисление | нет | `"low"` | `low` \| `medium` \| `high` — **вычисляется сервером**, см. 2.6.1 |
| `certificates` | массив строк | нет | `[]` | верхнеуровневое поле, отдельное от `nodes[].certificates` — назначение дублирования не документировано |
| `tempBlock` | строка | нет | — | тоже дублирует `cargoProfile.tempBlock` |
| `alerts` | массив строк | нет | `[]` | — |
| `reportStatus` | строка | нет | — | свободная строка, зеркалит `status` при переходах `report`/`approve` |

Узел (`nodes[i]`):

| Поле | Тип | Дефолт |
|---|---|---|
| `location`, `company`, `type`, `transport` | строка | — |
| `certificates` | массив строк | `[]` |
| `validationStatus` | перечисление `validated`\|`pending`\|`not_validated` | `pending` |
| `temperatureControl` | `{min, max}` чисел или `null` | `null` |
| `fragile` | булево | `false` |
| `backups` | массив `{location, company, transportType}` | `[]` |

Связи: `Lane.owner → User` (многие-к-одной, обязательная). Никаких связей с Company/Product/
Certification на уровне схемы нет — `certificates` в lane и в узле хранятся как свободные
строки, а не ссылки на реальные документы Certification. Это значит, что каталог
Company/Product/Certification и сущность Lane в донор-проекте **не связаны между собой** ни на
одном уровне, кроме совпадения предметной области.

*(`backend/models/Lane.js:1-56`)*

#### 2.6.1 Вычисление `riskLevel` — точная формула

Пересчитывается перед каждым сохранением (`pre('save')`):

1. `intermediaries` = все элементы `nodes`, кроме первого и последнего (`nodes[1..length-2]`).
   Важно: `origin`/`destination` — отдельные top-level поля, не элементы `nodes`; то, что здесь
   называется "промежуточными", — это все узлы `nodes` за вычетом первого и последнего элемента
   самого этого массива, а не за вычетом origin/destination.
2. Если `intermediaries.length === 0` → `riskLevel = "low"`, дальнейший расчёт не идёт
   (явный guard от деления на ноль).
3. Иначе: `ratio` = (число промежуточных узлов, у которых `backups.length > 0`) делённое на
   `intermediaries.length`. `hasInvalid` = есть ли хоть один промежуточный узел с
   `validationStatus === "not_validated"`.
4. Если `hasInvalid` ИЛИ `ratio === 0` → `"high"`.
5. Иначе если `ratio < 0.5` → `"medium"`.
6. Иначе → `"low"`.

Температура, сертификаты, компании, тип транспорта в формуле **не участвуют вообще** — это
чисто топологический показатель избыточности маршрута (доля точек с резервным вариантом) плюс
факт наличия непровалидированной точки.

*(`backend/models/Lane.js:59-76`)*

#### 2.6.2 Переходы состояний жизненного цикла

```
draft --[POST /lanes/:id/report]--> pending --[POST /lanes/:id/approve]--> live
```

| Переход | Кто инициирует | Требуемая роль | Проверки на входе |
|---|---|---|---|
| (создание) → `draft` | владелец | любой авторизованный | нет валидации полей вообще — `POST /lanes` принимает любое тело |
| `draft` → `pending` | владелец (`POST /lanes/:id/report`) | только владелец записи (изоляция по `owner`) | лейн должен существовать и принадлежать вызывающему; никакой проверки текущего `status` перед переходом нет — можно вызвать `report` даже на уже `pending`/`live` лейне |
| `pending` → `live` | **не владелец, а проверяющий** (`POST /lanes/:id/approve`) | `admin` или `auditor_qa` | лейн ищется **без фильтра по владельцу** — то есть любой admin/auditor может подтвердить чужой лейн; проверки текущего `status` тоже нет |

Обратного перехода (`pending → draft`, «отклонить») не существует — только `report` и
`approve`. Состояния `active` и `archived` не достижимы ни через один route.

*(`backend/routes/lanes.js`)*

### 2.7 Полный список эндпоинтов

| Метод | Путь | Роль | Изоляция по владельцу |
|---|---|---|---|
| `GET` | `/health` | публичный | — |
| `POST` | `/auth/register` | публичный | самостоятельно выбираемая роль ограничена (`user`/`pharma_company`/`logistics_provider`) |
| `POST` | `/auth/login` | публичный | — |
| `POST` | `/auth/verify-email` | публичный (по токену) | — |
| `POST` | `/auth/resend-verification` | публичный | — |
| `POST` | `/auth/forgot-password` | публичный | — |
| `POST` | `/auth/reset-password` | публичный (по токену) | — |
| `GET` | `/auth/me` | любой авторизованный | себя |
| `GET` | `/companies` | любой авторизованный | нет (общий каталог, чтение открыто всем) |
| `POST` / `PUT` | `/companies`, `/companies/:id` | `admin` | нет владельца в схеме — единственный барьер это роль |
| `GET` | `/companies/:id` | любой авторизованный | нет |
| `GET` | `/products`, `/products/:id` | любой авторизованный | нет |
| `POST` / `PUT` | `/products`, `/products/:id` | `admin` | нет |
| `GET` | `/certifications`, `/certifications/:id` | любой авторизованный | нет |
| `POST` / `PUT` | `/certifications`, `/certifications/:id` | `admin` | нет |
| `POST` | `/certifications/seed-defaults` | `admin` | — |
| `POST` | `/lanes` | любой авторизованный | владелец = вызывающий |
| `GET` | `/lanes` | любой авторизованный | только свои (`owner` фильтр), плюс необязательные `?status=`, `?riskLevel=` |
| `GET` / `PUT` / `DELETE` | `/lanes/:id` | владелец | да, строго по `owner` |
| `POST` | `/lanes/:id/report` | владелец | да |
| `POST` | `/lanes/:id/approve` | `admin` или `auditor_qa` | **нет** — любой approver видит и подтверждает любой лейн |

---

## Шаг 3. Gap-анализ против Project-lab

| Сущность/фича | Есть в Project-lab? | Где именно (файл) | Чего не хватает | Нужен ли перенос |
|---|---|---|---|---|
| Пользователь / регистрация / логин | Да, но по-другому | Backend: `main.go` (`registerUser`/`loginUser`, таблица `users`); Frontend: `pages/auth/auth.component.ts` + `core/session.store.ts` | Backend не знает про `role`, `email_verified`, компанию. Frontend вообще не ходит на backend — логин чисто клиентский | Частично — backend уже ближе к донору, чем фронт; сама связка фронт↔бэк отсутствует (см. Шаг 5) |
| Компания (Company) | Нет | — | Полностью отсутствует и на бэке, и на фронте | Да, если решится Шаг 5 в пользу интеграции |
| Продукт (Product) | Нет | — | Полностью отсутствует | Да / нет — см. п. 3.3, это самая сомнительная часть донора |
| Сертификация (Certification) | Нет как сущность | `Project-lab-frontend` нигде не хранит сертификаты как данные — они не упоминаются вовсе (в отличие от донора, где они хотя бы объявлены как каталог) | Полностью отсутствует | Спорно — см. п. 3.3 |
| Lane (маршрут) | Да, причём значительно богаче | `Project-lab-frontend/src/app/core/lane-workspace.store.ts`, `core/models.ts` (`LaneVariant`, `LaneStop`) | Нет владельца/ролей (весь стейт локальный), нет lifecycle-машины `draft→pending→live` (`laneStatus` — свободная строка, а не enum с переходами) | Не переносить структуру Lane целиком — моя версия богаче полями (`stops[].planItems`, группы лейнов, отчёты); перенести стоит **только сам факт наличия lifecycle со статусами и ролью approve**, если будет решён Шаг 5 |
| Риск-скоринг | Да, свой, независимый | `core/risk-engine.service.ts` | — | **Не переносить.** Моя формула (transport mode 30% + checkpoint complexity + carrier reliability 25% + route length + backup factor, выход 1–10 + health-score 0–100) заметно богаче и honest про 5 факторов, чем формула донора (только доля backup-узлов + факт невалидированной точки, выход low/medium/high). См. п. 3.1 |
| Карта маршрута (supply-chain-map) | Да | `shared/supply-chain-map/` | — | Не переносить — у меня уже есть интерактивная SVG-карта с zoom/pan; у донора фронтенд карты не аудировался (не нужен по правилам) |
| Lane Builder / Lane Editor (создание/редактирование лейна) | Да, полнее донора | `pages/lane-builder/`, `pages/lane-editor/` | — | Не переносить — см. п. 3.1 |
| Группы лейнов (основной + альтернативные/backup маршруты) | Да | `lane-workspace.store.ts` (`LaneGroup`, `customGroups`) | У донора такой концепции нет вообще | — |
| Отчёты (risk scenario reports) | Да, но другая сущность | `lane-workspace.store.ts` (`ReportRow`/`saveReport`) — список сценариев риска с owner/status/variance | Не путать с донор-lifecycle `report`/`approve` — это два разных смысла слова "report" | Не переносить — это не одно и то же понятие |

### 3.1 Что из донора у меня уже реализовано и лучше

- **`risk-engine.service.ts` сильнее `models/Lane.js`.** Донор считает риск по одному
  топологическому фактору (доля backup-узлов) плюс бинарному флагу валидации — итог всего 3
  ступени (`low`/`medium`/`high`). Моя версия — взвешенная композиция из 5 факторов (режим
  транспорта, сложность по числу чекпоинтов, надёжность перевозчика, длина маршрута, наличие
  backup) с непрерывной шкалой 1–10 плюс отдельный health-score 0–100. Перенос не нужен — если
  что и стоило бы взять у донора, так это саму *идею* завязывать риск на резервирование
  (backup), но она уже есть и у меня (`backupFactor`, `backupCount`).
- **`lane-workspace.store.ts` / `lane-builder` / `lane-editor` сильнее донора.** У донора
  создание лейна — это просто `POST /lanes` с телом без какой-либо валидации полей;
  редактирование узлов не документировано отдельным UI-слоем (аудит донора подтвердил, что
  большая часть фронтенд-функциональности вообще не связана с бэкендом). У меня — полноценный
  builder с автокомплитом локаций, сегментами перевозки, чекпоинтами, привязкой к группам
  лейнов, персистентным редактором свойств. Переносить нечего.
- **`supply-chain-map`** — у донора собственного фронтенда для карты не подтверждено (фронтенд
  донора не проверялся по правилам этой задачи, но по независимому аудиту `AUDIT_REPORT.md`
  основная часть фронтенда — статика/моки). Считаю свою реализацию самодостаточной.

### 3.2 Что у донора есть, а у меня нет вообще

- **`Company`/`Product`/`Certification` как отдельные сущности** — у меня в модели этих
  понятий нет вовсе; ближайший аналог — свободные строковые поля (`type`, `facility`,
  `complianceStatus` у `LaneStop`), без какой-либо нормализации или переиспользуемого
  справочника.
- **Ролевая модель (`user`/`pharma_company`/`logistics_provider`/`auditor_qa`/`admin`)** —
  у меня в бэкенде ролей нет вообще (просто пользователь), а на фронте роль как понятие не
  существует (сессия — это только email).
- **Машина состояний lifecycle `draft → pending → live` с ролевым разделением
  "инициатор"/"подтверждающий"** — у меня `laneStatus` это просто одна из четырёх свободных
  строк (`Active`/`Contingency`/`Draft`/`Archived`), без каких-либо проверок, кто и когда может
  её менять.

### 3.3 Что из донора не стоит брать даже даром

- **Сам факт отсутствия связи каталога (Company/Product/Certification) с Lane.** В модели
  донора `Lane.certificates` и `Lane.nodes[].certificates` — это свободные строки, а не ссылки
  на реальные документы `Certification`. То есть даже в самом донор-проекте каталог
  сертификатов существует параллельно лейнам, а не используется ими. Переносить эту
  несвязанность вместе с сущностями бессмысленно — если переносить каталог, то сразу с
  реальной ссылочной целостностью, которой в оригинале нет.
- **`Lane.status` enum со значением `"active"`.** Аудит донора (`AUDIT_REPORT.md`, п. 2.7/раздел
  3) явно фиксирует, что это значение никогда не устанавливается ни одним route и отсутствует
  в списке допустимых фильтров — мёртвый вариант enum. Переносить не нужно, только
  `draft`/`pending`/`live` (и по желанию `archived`, тоже нигде не используемый, но хотя бы
  логически осмысленный как терминальное состояние).
- **`approve` без изоляции по владельцу.** Аудит донора отдельно фиксирует это как осознанный,
  но потенциально спорный момент: сама механика "проверяющий видит и подтверждает любой чужой
  лейн" может быть намеренной (это и есть роль аудитора), но её стоит переносить только если
  явно решено, что `auditor_qa`/`admin` должны видеть чужие данные — иначе это тот же паттерн
  IDOR, который аудит уже находил и чинил на `Company`/`Product`/`Certification` того же
  проекта.
- **Дублирующиеся поля `Lane.tempBlock` / `Lane.cargoProfile.tempBlock` и
  `Lane.certificates` / `Lane.nodes[].certificates`.** Ни разу не объяснено в коде донора, зачем
  нужны оба варианта одновременно. Переносить дублирование без понимания его смысла — плодить
  ту же неопределённость у себя.

---

## Шаг 4. Что означает перенос на моём стеке (проект, без реализации)

### 4.1 Postgres — DDL-набросок

Сейчас схема БД в проекте нигде не версионируется (`main.go` просто выполняет `CREATE TABLE
IF NOT EXISTS` при старте, судя по `initDB()`) — для переноса это первое, что стоит
пересмотреть: минимально, пронумерованные `.sql`-файлы миграций (`0001_init.sql`,
`0002_add_companies.sql`, …), применяемые вручную или через простой раннер до подключения
`golang-migrate`; отдельная таблица `schema_migrations` с номером последней применённой
миграции, чтобы `initDB()` мог проверить версию при старте и упасть с понятным сообщением, если
схема отстала.

Набросок таблиц под недостающие сущности (типы условные, под `lib/pq`):

```sql
-- уже есть: users(id, name, email, password)
-- потребует добавления колонок под донора:
ALTER TABLE users ADD COLUMN role TEXT NOT NULL DEFAULT 'user';
ALTER TABLE users ADD COLUMN company_id INTEGER REFERENCES companies(id);
ALTER TABLE users ADD COLUMN email_verified BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE users ADD COLUMN verification_token TEXT;
ALTER TABLE users ADD COLUMN reset_token TEXT;
ALTER TABLE users ADD COLUMN reset_token_expires TIMESTAMPTZ;

CREATE TABLE companies (
  id SERIAL PRIMARY KEY,
  name TEXT NOT NULL,
  email TEXT UNIQUE,
  location TEXT NOT NULL DEFAULT '',
  contact TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE products (
  id SERIAL PRIMARY KEY,
  name TEXT NOT NULL,
  pharma_type TEXT NOT NULL,
  temp_min NUMERIC NOT NULL,
  temp_max NUMERIC NOT NULL CHECK (temp_max >= temp_min),
  specifications TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE certifications (
  id SERIAL PRIMARY KEY,
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT ''
);

CREATE TABLE product_certifications (
  product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,
  certification_id INTEGER NOT NULL REFERENCES certifications(id) ON DELETE CASCADE,
  PRIMARY KEY (product_id, certification_id)
);

CREATE TABLE lanes (
  id SERIAL PRIMARY KEY,
  owner_id INTEGER NOT NULL REFERENCES users(id),
  status TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','pending','live','archived')),
  origin_city TEXT, origin_country TEXT, origin_code TEXT, origin_company TEXT,
  destination_city TEXT, destination_country TEXT, destination_code TEXT, destination_company TEXT,
  cargo_profile JSONB NOT NULL DEFAULT '{}',
  risk_level TEXT NOT NULL DEFAULT 'low' CHECK (risk_level IN ('low','medium','high')),
  report_status TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE lane_nodes (
  id SERIAL PRIMARY KEY,
  lane_id INTEGER NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
  position INTEGER NOT NULL,           -- порядок узла в маршруте — заменяет позиционную семантику массива Mongo
  location TEXT, company TEXT, type TEXT, transport TEXT,
  validation_status TEXT NOT NULL DEFAULT 'pending' CHECK (validation_status IN ('validated','pending','not_validated')),
  temp_min NUMERIC, temp_max NUMERIC,
  fragile BOOLEAN NOT NULL DEFAULT false,
  UNIQUE (lane_id, position)
);

CREATE TABLE lane_node_certificates (   -- было nodes[].certificates: string[]
  lane_node_id INTEGER NOT NULL REFERENCES lane_nodes(id) ON DELETE CASCADE,
  certification_id INTEGER REFERENCES certifications(id),  -- шанс наконец связать по-настоящему, а не строкой
  label TEXT                                                -- на случай значений без реальной сертификации в каталоге
);

CREATE TABLE lane_node_backups (        -- было nodes[].backups: {location, company, transportType}[]
  id SERIAL PRIMARY KEY,
  lane_node_id INTEGER NOT NULL REFERENCES lane_nodes(id) ON DELETE CASCADE,
  location TEXT, company TEXT, transport_type TEXT
);

CREATE TABLE lane_alerts (              -- было alerts: string[]
  id SERIAL PRIMARY KEY,
  lane_id INTEGER NOT NULL REFERENCES lanes(id) ON DELETE CASCADE,
  message TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

Осознанно **не переносится**: `status = 'active'` (мёртвый вариант у донора, см. п. 3.3),
дублирующиеся `tempBlock`/`certificates`-поля верхнего уровня Lane — оставлен один источник
истины на таблицу.

### 4.2 Go — новые хендлеры (сигнатуры, без реализации)

Если решится Вариант 2 из Шага 5 (см. ниже) — список новых хендлеров и их вероятное
расположение:

```go
// companies.go (новый файл)
func listCompanies(w http.ResponseWriter, r *http.Request)
func createCompany(w http.ResponseWriter, r *http.Request)   // требует роль admin
func getCompany(w http.ResponseWriter, r *http.Request)
func updateCompany(w http.ResponseWriter, r *http.Request)   // требует роль admin

// products.go (новый файл)
func listProducts(w http.ResponseWriter, r *http.Request)
func createProduct(w http.ResponseWriter, r *http.Request)   // требует роль admin
func getProduct(w http.ResponseWriter, r *http.Request)
func updateProduct(w http.ResponseWriter, r *http.Request)   // требует роль admin

// certifications.go (новый файл)
func listCertifications(w http.ResponseWriter, r *http.Request)
func createCertification(w http.ResponseWriter, r *http.Request) // требует роль admin
func getCertification(w http.ResponseWriter, r *http.Request)
func updateCertification(w http.ResponseWriter, r *http.Request) // требует роль admin

// lanes.go (новый файл)
func createLane(w http.ResponseWriter, r *http.Request)          // owner = текущий пользователь
func listLanes(w http.ResponseWriter, r *http.Request)           // фильтр по owner, ?status=, ?riskLevel=
func getLane(w http.ResponseWriter, r *http.Request)             // owner-scoped
func updateLane(w http.ResponseWriter, r *http.Request)          // owner-scoped
func deleteLane(w http.ResponseWriter, r *http.Request)          // owner-scoped
func reportLane(w http.ResponseWriter, r *http.Request)          // owner-scoped, draft -> pending
func approveLane(w http.ResponseWriter, r *http.Request)         // роль admin/auditor_qa, pending -> live

// riskengine.go (новый файл) — чистая функция, портируется по формуле из 2.6.1,
// но с готовым каноническим решением, что делать при переносе на SQL-строки узлов
// (нужен ORDER BY position при выборке nodes перед пересчётом)
func computeLaneRiskLevel(nodes []LaneNode) string

// middleware.go (расширение существующего)
func requireRole(roles ...string) func(http.HandlerFunc) http.HandlerFunc
```

**Отдельный вопрос: разумно ли и дальше держать всё в одном `main.go` на 840 строк.** Нет —
840 строк уже сейчас на грани читаемости для одного файла, а добавление 4 новых сущностей
(≈20+ новых хендлеров, новые модели, новый middleware) увеличит файл минимум вдвое-втрое. Стоит
резать на пакеты уже на этом этапе, а не постфактум: например `internal/db` (подключение +
миграции), `internal/auth` (текущие `registerUser`/`loginUser` + новый `requireRole`),
`internal/lanes`, `internal/catalog` (companies/products/certifications), оставив `main.go`
только сборкой роутера и запуском сервера.

### 4.3 Различия хранилищ — где документная модель Mongo не ложится на реляционную напрямую

| Место | Проблема | Реляционное решение |
|---|---|---|
| `Lane.nodes` — вложенный массив документов | В Postgres нет вложенных массивов документов первого класса (без `JSONB`, который жертвует ссылочной целостностью) | Отдельная таблица `lane_nodes` с `lane_id` внешним ключом и `position` для сохранения порядка (в Mongo порядок — это позиция в массиве, в SQL это нужно делать явным полем) |
| `nodes[].backups` — вложенный массив внутри вложенного массива | Двойная вложенность вообще не имеет прямого реляционного эквивалента | Отдельная таблица `lane_node_backups`, ссылающаяся на `lane_nodes.id` |
| `nodes[].certificates` — массив свободных строк | В SQL массив строк без справочника — это `TEXT[]` (доступно в Postgres, но не по-реляционному) либо join-таблица | Раз уж переносим `Certification` как отдельную таблицу — сразу связать через `lane_node_certificates` с `certification_id`, а не хранить строки: это чинит несвязанность, отмеченную в п. 3.3, а не переносит её |
| `Lane.cargoProfile` — вложенный объект фиксированной формы | Не массив, просто вложенный документ — с этим Postgres справляется двумя способами | Либо развернуть в колонки (`cargo_product_type`, `cargo_weight`, …) для честной схемы с типами и constraint-ами, либо оставить `JSONB`, если поля продолжат часто меняться; предлагаю колонки — форма `cargoProfile` в доноре стабильна (7 полей, не менялась) |
| Отсутствие схемы/валидации на уровне БД (Mongoose схема — это только уровень приложения, не СУБД) | В доноре ничего не мешает вставить в базу мимо Mongoose-валидации (например, напрямую через `mongosh`) | Postgres `CHECK`-constraints (`status IN (...)`, `temp_max >= temp_min`) переносят часть валидации на уровень СУБД — это осознанное усиление, а не точная копия поведения донора |
| `Lane.owner` — единственная сущность с изоляцией; `Company`/`Product`/`Certification` — без владельца вовсе | В реляционной модели это нормально отражается напрямую — `owner_id` только у `lanes`, у остальных таблиц колонки владельца просто нет | Без изменений, схема выше это уже отражает |

---

## Шаг 5. Главная развилка — два варианта, без решения

Мой Angular сознательно не ходит на бэкенд: логин фейковый (`SessionStore.login()` пишет
только в `localStorage`), весь домен (`LaneWorkspaceStore`) — тоже локальный. Значит **любые**
перенесённые из донора сущности (Company/Product/Certification/lifecycle) останутся мёртвыми
данными на бэкенде, пока фронт и бэк не связаны реальными HTTP-запросами.

### Вариант 1 — оставить прототипом

Фичи донора (если решено их вообще брать — см. Шаг 3.3) реализуются **только во фронте**, поверх
существующего `localStorage`-стейта: например, добавить `Company`/`Product`/`Certification` как
ещё три `signal`-хранилища рядом с `laneStops`/`customLanes` в `lane-workspace.store.ts`, плюс
enum-based `laneStatus` вместо свободной строки с переходами `draft→pending→live`, ограниченными
локальной "ролью" в `SessionStore`.

**Что сломается в первую очередь:** ничего критично не сломается — это аддитивное изменение
поверх работающего прототипа. Главный риск — усложнение `lane-workspace.store.ts` (сейчас 667
строк), который и так несёт всю доменную логику одним файлом; добавление 3 новых сущностей
потребует его разделения на несколько store-сервисов уже на этом шаге, а не потом.

**Оценка:** 2–3 человеко-дня (типы в `models.ts`, три store-сервиса по образцу существующих,
UI-экраны для просмотра/CRUD каталога, enum-переходы для `laneStatus` с проверкой роли из
`SessionStore`). Backend при этом не меняется вообще.

### Вариант 2 — связать фронт с Go-бэкендом

Что конкретно придётся переписать, поимённо:

- **`session.store.ts`** — заменить `login()`/фейковую сессию на реальный HTTP-запрos к
  `/api/login` (или новому `/api/auth/login`, если бэкенд получит переработанный auth-слой из
  Шага 4.2), хранение JWT вместо просто email, `logout()` — очистка токена.
- **`lane-workspace.store.ts`** — сейчас каждый метод (`createLane`, `saveStop`, `deleteReport`
  и т.д.) синхронно мутирует сигнал и сразу пишет в `localStorage`. При реальном бэкенде каждый
  такой метод становится асинхронным HTTP-вызовом с обработкой ошибок сети/сервера, оптимистичным
  или пессимистичным обновлением UI, состояниями загрузки. Это переписывание, а не патч — сама
  сигнатура большинства публичных методов меняется (`boolean` → `Promise<boolean>` и т.п.).
- **Все шесть экранов** (`auth`, `lane-builder`, `lane-editor`, `all-lanes`, `analysis`,
  `lane-overview`) — каждый сейчас читает `store.someSignal()` синхронно в шаблоне; после
  перехода на асинхронные данные потребуются состояния загрузки/ошибки в каждом компоненте,
  плюс `analysis`/`lane-overview` используют клиентский риск-движок, которому нужно решить,
  считает ли он риск локально (как сейчас) или доверяет полю `riskLevel`/аналогичному с бэкенда
  (два источника правды, как уже было отмечено в аудите донора для его собственного фронтенда —
  см. `AUDIT_REPORT.md`, п. 2.7).
- **HTTP-слой** — сейчас в проекте нет ни одного `HttpClient`-вызова; нужно добавить
  `provideHttpClient()`, интерсептор для JWT-заголовка, типизированный API-сервис (аналог `api.ts`
  у донора, но для Angular).
- **Реальная авторизация** — `auth.guard.ts` уже существует (файл есть в `core/`), но, судя по
  структуре, сейчас, скорее всего, не привязан к реальной проверке токена на бэкенде — его
  логику тоже придётся пересмотреть под реальную сессию.
- **Обработка ошибок** — сейчас `ToastService` используется для UX-сообщений о локальных
  валидациях (`"Lane label is required"` и т.п.); после интеграции добавляются сетевые ошибки,
  4xx/5xx от бэкенда, разлогинивание по истёкшему токену.

**Что сломается в первую очередь:** демо-данные (`demo-data.ts`, 527 строк захардкоженных
лейнов/групп/отчётов, на которых сейчас держится всё первое впечатление от продукта) перестанут
быть источником правды — либо их нужно засеять на бэкенде отдельным скриптом, либо продукт на
время интеграции визуально "опустеет" при первом запуске с чистой БД.

**Оценка:** 8–12 человеко-дней (переписывание `lane-workspace.store.ts` и HTTP-слоя — основная
часть; каждый из шести экранов — по 0.5–1 дню на адаптацию под асинхронные данные и
состояния загрузки/ошибки; плюс сама бэкенд-часть из Шага 4, которая отдельно оценивается в
рамках Go/Postgres-работы, здесь не включена).

**Решение не принимаю — выбор за тобой.**

---

## Результат этого этапа

- `Project-lab-backend/CLAUDE.md`, `Project-lab-frontend/CLAUDE.md` — созданы.
- Этот файл (`Project-lab-backend/docs/PORTING_SPEC.md`) — шаги 2–5.
- `4VISO-main` физически вынесен из рабочего воркспейса в
  `C:\Users\knile\OneDrive\Web Fundamentals\_reference\4VISO-main`.
- Проверка на остатки донора в `Project-lab` (`mongo`/`mongoose`/`vite`/`railway`/`BYPASS_AUTH`)
  — ничего не найдено; несколько ложных срабатываний (`vitest` — легитимная зависимость этого
  же проекта, "Mongolia" в geojson-данных карты, "vIte" внутри слова "NavItem").

Код не писался. Ждём подтверждения по Шагу 5.
