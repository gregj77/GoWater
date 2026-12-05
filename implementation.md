# GoWater – Plan implementacji

Aplikacja w Go do pełnej kontroli kontrolera ESP32 (zbiornik CWU) przez
`gRPCModbusAdapter`. Rozbudowa istniejącej aplikacji o **REST API**,
**metryki Prometheus** oraz **UI webowe** (serwowane z tego samego procesu Go).

---

## 1. Cel i zakres

Rozbudowa istniejącej aplikacji GoWater o:

1. **REST API** umożliwiające pełną kontrolę ESP32 (temperatura kotła, pompa
   ciepła, reguły, konfiguracja) oraz odczyt stanu.
2. **Metryki Prometheus** – standardowe metryki procesu Go + metryki domenowe
   (temperatury, stan kotła, stan reguł).
3. **Frontend webowy** (vanilla HTML/CSS/JavaScript + jQuery) do monitorowania
   i sterowania, embedowany w binarkę Go (`embed.FS`).

### Co już działa

| Funkcja | Stan |
| :--- | :--- |
| Odczyt statusu zbiornika (`WATER_TANK_COMBINED_STATUS`) | ✅ |
| Odczyt bilansu energii (`CURRENT_POWER`) | ✅ |
| Przekazywanie bilansu energii do ESP32 (`NOTIFY_WATER_TANK_WITH_ENERGY_BALANCE`) | ✅ |
| REST API odczytu i zapisu (`/api/v1`) | ✅ |
| Metryki Prometheus (`/metrics`) | ✅ |
| UI webowe (dark theme, polling, `embed.FS`) | ✅ |
| HTTP server na `:8088` (UI + API + health) | ✅ |

---

## 2. Architektura docelowa

```
GoWater
├── cmd/server/main.go                      # entry point (rozszerzony)
├── internal/
│   ├── models/
│   │   └── watertank.go                    # modele: status, rules, config
│   ├── service/
│   │   ├── devices_status_reader.go        # strumienie gRPC -> cache (rozszerzony)
│   │   ├── water_tank_controller.go        # pętla bilansu energii (bez zmian)
│   │   └── tank_service.go                 # 🆕 cache stanu + logika biznesowa
│   ├── grpc/
│   │   └── client.go                       # 🆕 wrapper nad SDK gRPC
│   ├── metrics/
│   │   └── metrics.go                      # 🆕 rejestracja i aktualizacja metryk
│   ├── db/
│   │   └── db.go                           # 🆕 połączenie MySQL, connection pool
│   ├── scheduler/                          # 🆕 silnik harmonogramu
│   │   ├── models.go                       # Schedule, Trigger, Action
│   │   ├── store.go                        # CRUD MySQL (sqlx)
│   │   ├── executor.go                     # wykonuje akcje -> grpc.Client
│   │   └── scheduler.go                    # główna pętla (ticker 60s)
│   └── api/
│       ├── router.go                       # 🆕 router (chi) + CORS
│       ├── handler.go                      # 🆕 handlery HTTP
│       └── middleware.go                   # 🆕 logging / recovery
├── ui/                                     # 🆕 vanilla HTML/CSS/JS + jQuery (embed)
│   ├── index.html                          # single-page dashboard
│   ├── assets/
│   │   ├── app.css                         # dark theme
│   │   ├── app.js                          # polling + commands
│   │   ├── jquery-3.7.1.min.js             # vendored (offline-friendly)
│   │   └── favicon.svg
│   ├── embed.go                            # embed.FS + HTTP handler
│   └── embed_test.go
├── migrations/
│   └── 001_create_schedules.sql            # 🆕 tabela schedules (MySQL)
├── Dockerfile                              # build wieloetapowy (Go -> Alpine)
└── go.mod
```

### Przepływ danych

```
             strumienie gRPC (subscribeForDeviceData)
gRPCModbusAdapter ────────────────────────────────► StatusReader
                                                        │
                                                        ▼
                          TankService (cache, mutex) ──► Metrics (gauge)
                                                        │
                              REST API (chi) ◄──────────┘
                                    │
                                    ▼
                              UI (embed.FS) + klienci HTTP
                                    │
             komendy (writeDeviceCommand) ◄─── TankService / grpc.Client
                                    │                    ▲
                                    ▼                    │
gRPCModbusAdapter ──────────────────────────────────► ESP32
                                                         ▲
                                                         │ komendy
                          Scheduler (ticker 60s) ────────┘
                                    │
                                    ▼
                              MySQL: schedules
```

---

## 3. REST API – pełny zakres

### 3.1 Endpointy odczytu (GET) – dane z cache (strumienie w tle)

| # | Metoda | Ścieżka | Źródło (gRPC stream) | Interwał |
| :--- | :--- | :--- | :--- | :--- |
| 1 | `GET` | `/api/v1/watertank/status` | `WATER_TANK_COMBINED_STATUS` | 60 s |
| 2 | `GET` | `/api/v1/watertank/rules` | `ACTIVE_RULES` + `ENABLED_RULES` scalone po `id` | 10 min |
| 3 | `GET` | `/api/v1/watertank/config` | 5× config read (strumień) | 10 min |
| 4 | `GET` | `/api/v1/energy/current` | `CURRENT_POWER` | 45 s |

**Format `/api/v1/watertank/rules`** – jedna scalona lista (agregacja po `id`):

```json
{
  "rules": [
    {"id": 1,     "name": "MIN_TEMPERATURE",       "isActive": true,  "isEnabled": true},
    {"id": 2,     "name": "HIGH_PRODUCTION_YIELD",  "isActive": false, "isEnabled": true},
    {"id": 4,     "name": "HOT_WATER_BOOST",        "isActive": false, "isEnabled": false},
    {"id": 8,     "name": "LEGIONELLA",             "isActive": false, "isEnabled": false},
    {"id": 16,    "name": "LOW_TEMPERATURE_BOOST",  "isActive": true,  "isEnabled": true},
    {"id": 16384, "name": "HEAT_PUMP_CONTROL",      "isActive": true,  "isEnabled": true},
    {"id": 32768, "name": "BOILER_CONTROL",         "isActive": true,  "isEnabled": true}
  ]
}
```

- `isActive` pochodzi z `ACTIVE_RULES` (rejestr 3),
- `isEnabled` pochodzi z `ENABLED_RULES` (rejestr 6),
- scalanie po polu `id`.

### 3.2 Endpointy sterowania (POST/PUT)

Wszystkie zapisy są synchroniczne względem adaptera (cmd `WriteDeviceCommand`
zwraca `success`). Sukces: `204 No Content`. Błędy: RFC 9457
`application/problem+json` (`422` walidacja, `404` nieznana reguła,
`503` brak cache reguł / adapter niedostępny, `504` timeout, `502` odrzucenie).

| # | Metoda | Ścieżka | Body | Efekt |
| :--- | :--- | :--- | :--- | :--- |
| 5 | `PUT` | `/api/v1/watertank/boiler` | `{"setpoint": "REQUEST_55_CELSIUS"}` | Wysyła manualny request temperatury; output rampuje |
| 6 | `PUT` | `/api/v1/watertank/heatpump` | `{"on": true}` | Włącza/wyłącza pompę ciepła |
| 7 | `PUT` | `/api/v1/watertank/rules/{name}` | `{"enabled": true}` | Włącza/wyłącza jedną regułę (maska liczona z cache) |
| 8 | `PUT` | `/api/v1/watertank/config` | `{"group": "minTemp", "param": "target", "value": 55}` | Zapisuje parametr |
| 9 | `POST` | `/api/v1/watertank/config/reset` | `{"mask": 65535}` | Resetuje konfigurację |
| 10 | `POST` | `/api/v1/energy/balance` | `{"watts": -700}` | Wysyła bilans energii |

Uwagi:
- `Name` reguły jest case-insensitive (np. `legionella` → `LEGIONELLA`).
- `PUT /rules/{name}` wymaga wypełnionego cache reguł; przy braku cache → `503`.
- Po sukcesie cache jest aktualizowany optymalistycznie (bez zmiany znacznika
  świeżości); jeśli w międzyczasie strumień odświeży dane, świeższy odczyt
  wygrywa i optymistyczna wartość jest odrzucana.
- `ResetConfig` uruchamia w tle pełny odczyt configu, żeby nie czekać do
  następnego interwału strumienia.
- Po `PUT /heatpump` cache dostaje krótki overlay (10 s), który chroni stan
  przekaźnika przed spóźnionym odczytem strumienia; kolejny odczyt jest
  źródłem prawdy.
- Nieznana trasa → `404`, zła metoda → `405`; oba jako `application/problem+json`.

### 3.3 Infrastruktura (już istnieje)

| # | Metoda | Ścieżka | Opis |
| :--- | :--- | :--- | :--- |
| 11 | `GET` | `/health` | Health check |
| 12 | `GET` | `/metrics` | Prometheus |

### 3.4 Dostępne wartości setpointów kotła

`REQUEST_25_CELSIUS`, `REQUEST_35_CELSIUS`, `REQUEST_45_CELSIUS`,
`REQUEST_55_CELSIUS`, `REQUEST_65_CELSIUS`, `REQUEST_75_CELSIUS`, `SWITCH_OFF`.

`PUT /boiler` wysyła manualny request keyed by requester `100`; `SWITCH_OFF`
usuwa tylko ten request. `status.boiler.outputTemperature` to live output
kontrolera (ramp 0.2 °C/s), a nie echo ostatniej komendy.

### 3.5 Dostępne nazwy reguł (dla PUT /rules/{name})

`MIN_TEMPERATURE`, `HIGH_PRODUCTION_YIELD`, `HOT_WATER_BOOST`, `LEGIONELLA`,
`LOW_TEMPERATURE_BOOST`, `HEAT_PUMP_CONTROL`, `BOILER_CONTROL`.

### 3.6 Parametry konfiguracji (dla PUT /config)

| `group` | `param` | `adapter name` | Zakres |
| :--- | :--- | :--- | :--- |
| `minTemp` | `trigger`, `target` | `minTempTrigger`, `minTempTarget` | 0–90 |
| `highProd` | `maxTankTemp` | `highProdMaxTank` | 0–90 |
| `highProd` | `minRunTime`, `confirmationTime`, `watchdogTimeout` | `highProdMinRunTime`, `highProdConfirmationTime`, `highProdWatchdogTimeout` | 0–255 |
| `highProd` | `pvThreshold` | `highProdPvThreshold` | -32768–32767 |
| `highProd` | `importLimit` | `highProdImportLimit` | 0–65535 |
| `lowTempBoost` | `trigger`, `target` | `lowTempBoostTrigger`, `lowTempBoostTarget` | 0–90 |
| `display` | `topColdMedium`, `topMediumHigh`, `bottomColdMedium`, `bottomMediumHigh` | `displayTopColdMedium`, ... | 0–90 |
| `boiler` | `sensorTimeoutMin`, `efficiencyTimeoutMin` | `boilerSensorTimeout`, `boilerEfficiencyTimeout` | 0–255 |

Walidacja zakresów jest w Go (`models.ConfigParamSpec`), a nie w UI/adapterze.

W UI zakładki konfiguracji są nazwane regułami: `minTemp` → `MIN_TEMPERATURE`,
`highProd` → `HIGH_PRODUCTION_YIELD`, `lowTempBoost` → `LOW_TEMPERATURE_BOOST`,
`boiler` → `BOILER_CONTROL`; `display` → `DISPLAY` (bez reguły automatyki).
Tooltip reguły pokazuje bieżące wartości parametrów z cache configu.

### 3.7 Maska resetu konfiguracji (dla POST /config/reset)

Bity zgodne z ID reguł: `bit0` = MinTemp, `bit1` = HighProd, `bit2` = HotWaterBoost,
`bit3` = Legionella, `bit4` = LowTempBoost, `bit5` = Display, `bit15` = BoilerControl.
`0xFFFF` = reset wszystkiego.

### 3.8 Endpointy harmonogramu (scheduler)

| # | Metoda | Ścieżka | Body | Efekt |
| :--- | :--- | :--- | :--- | :--- |
| 13 | `GET` | `/api/schedules` | — | Lista wszystkich harmonogramów |
| 14 | `POST` | `/api/schedules` | obiekt harmonogramu | Tworzy nowy harmonogram |
| 15 | `PUT` | `/api/schedules/{id}` | obiekt harmonogramu | Edytuje istniejący |
| 16 | `DELETE` | `/api/schedules/{id}` | — | Usuwa harmonogram |
| 17 | `POST` | `/api/schedules/{id}/toggle` | — | Włącza/wyłącza harmonogram |

**Format harmonogramu** (jednolity dla POST/PUT):

```json
{
  "name": "Legionella piątek",
  "trigger": {
    "type": "cron",
    "expr": "0 14 * * 5",
    "timezone": "Europe/Warsaw"
  },
  "action": {
    "type": "set_boiler",
    "payload": {"setpoint": "REQUEST_65_CELSIUS"}
  },
  "enabled": true
}
```

**Typy wyzwalaczy (`trigger.type`):**

| Wartość | Pola | Znaczenie |
| :--- | :--- | :--- |
| `cron` | `expr`, `timezone` | Cykliczny (wyrażenie cron, 5-polowe) |
| `once` | `at` (RFC3339) | Jednorazowy (konkretna data i godzina) |

**Typy akcji (`action.type`) — mapują się na endpointy sterowania:**

| `action.type` | `payload` | Odpowiada endpointowi |
| :--- | :--- | :--- |
| `set_boiler` | `{"setpoint": "REQUEST_65_CELSIUS"}` | `PUT /api/v1/watertank/boiler` |
| `toggle_heatpump` | `{"on": true}` | `PUT /api/v1/watertank/heatpump` |
| `set_rules` | `{"rules": ["MIN_TEMPERATURE", ...]}` | `PUT /api/v1/watertank/rules/{name}` (per rule) |
| `write_config` | `{"group": "minTemp", "param": "target", "value": 55}` | `PUT /api/v1/watertank/config` |
| `reset_config` | `{"mask": 65535}` | `POST /api/v1/watertank/config/reset` |

---

## 4. Metryki Prometheus

### 4.1 Standardowe metryki procesu Go

Rejestrowane przez bibliotekę `github.com/prometheus/client_golang`:

```go
import (
    "github.com/prometheus/client_golang/prometheus"
    "github.com/prometheus/client_golang/prometheus/collectors"
)

prometheus.MustRegister(collectors.NewGoCollector())                                        // goroutines, GC, memory
prometheus.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))   // CPU, FD, RSS
```

Daje m.in.: `go_goroutines`, `go_memstats_*`, `process_cpu_seconds_total`,
`process_resident_memory_bytes`, `process_open_fds`.

### 4.2 Metryki domenowe (Gauge)

| Nazwa metryki | Etykiety | Źródło | Opis |
| :--- | :--- | :--- | :--- |
| `watertank_top_temperature_celsius` | — | rejestr 0 (`status.top.temperature`) | Temperatura górna zbiornika |
| `watertank_bottom_temperature_celsius` | — | rejestr 1 (`status.bottom.temperature`) | Temperatura dolna zbiornika |
| `watertank_heat_pump_relay_on` | — | rejestr 2 (`status.heatPump.relayOn`) | Stan przekaźnika pompy ciepła (`0`/`1`) |
| `watertank_requested_temperature_celsius` | — | rejestr 2 (`status.boiler.outputTemperature`) | Temperatura zadana pieca gazowego (analogowe wyjście MCP41010); `90` = OFF |
| `watertank_rule_active` | `rule_id`, `rule_name` | `ACTIVE_RULES` (rejestr 3) | Czy reguła jest aktywna (`0`/`1`) |
| `watertank_rule_enabled` | `rule_id`, `rule_name` | `ENABLED_RULES` (rejestr 6) | Czy reguła jest włączona (`0`/`1`) |

**Uwaga:** `watertank_requested_temperature_celsius` pochodzi z rejestru 2
(`BOILER_CONTROL_REGISTER`). MCP41010 emuluje czujnik NTC, więc wartość ta
reprezentuje temperaturę, którą ESP32 aktualnie wystawia na potencjometrze
(setpoint pieca gazowego, z uwzględnieniem rampingu `BoilerControlRule`). Nie jest to
fizycznie zmierzona temperatura wyjściowa.

**Kontrakt docelowy:** adapter powinien zwracać `boiler.outputTemperature`
(analogowa temperatura dla pieca gazowego; `90` = OFF) oraz
`heatPump.relayOn` (stan przekaźnika pompy ciepła), bez `boiler.isRelayOn`.
GoWater nie utrzymuje fallbacku dla starego kształtu.

Metryki domenowe aktualizowane są przy każdym odświeżeniu cache:
- temperatury/boiler – co ~60 s,
- reguły – co 10 min.

---

## 5. Zmiany w istniejącym kodzie

| Plik | Zmiana |
| :--- | :--- |
| `models/watertank.go` | Nowy model `RuleStatus` z `isActive` + `isEnabled`; `WaterTankStatus` bez pola `rules`; model `WaterTankConfig` |
| `devices_status_reader.go` | Subskrypcja `ACTIVE_RULES` + `ENABLED_RULES` (10 min); publikacja do `TankService` |
| `water_tank_controller.go` | Bez większych zmian (forwarduje bilans energii) |
| `cmd/server/main.go` | Integracja: `grpc.Client`, `TankService`, REST router, rejestracja metryk |
| `Dockerfile` | Build Go (UI jest embedowane przez `embed.FS`, bez etapu Node) |

### Nowe moduły

| Plik | Zawartość |
| :--- | :--- |
| `internal/grpc/client.go` | Wrapper nad SDK: `GetCombinedStatus`, `GetRules`, `GetConfig`, `SetBoiler`, `SetHeatPump`, `SetRules`, `WriteConfig`, `ResetConfig`, `NotifyEnergy` |
| `internal/service/tank_service.go` | Cache stanu (mutex) + logika biznesowa; aktualizacja metryk |
| `internal/metrics/metrics.go` | Definicje i rejestracja gauge'ów + standardowych kolektorów |
| `internal/db/db.go` | Połączenie MySQL (sqlx), connection pool, ping health |
| `internal/scheduler/models.go` | Struktury: `Schedule`, `Trigger`, `Action` |
| `internal/scheduler/store.go` | CRUD harmonogramów w MySQL |
| `internal/scheduler/executor.go` | Wykonawca akcji (wywołuje `grpc.Client`) |
| `internal/scheduler/scheduler.go` | Główna pętla harmonogramu (ticker 60 s) |
| `internal/api/router.go`, `handler.go`, `middleware.go` | REST API (chi + CORS + logging/recovery) |
| `migrations/001_create_schedules.sql` | Migracja tabeli `schedules` (MySQL) |
| `ui/` | Frontend vanilla HTML/CSS/JS + jQuery, `embed.FS`, polling REST API |

---

## 6. Stack technologiczny

| Warstwa | Technologia |
| :--- | :--- |
| Backend HTTP Router | `github.com/go-chi/chi/v5` + `github.com/go-chi/cors` |
| Walidacja requestów | `github.com/go-playground/validator/v10` (tagi `validate`) + rejestry domenowe Go |
| gRPC | `google.golang.org/grpc` + SDK `grpc2modbus-sdk-go` |
| Metryki | `github.com/prometheus/client_golang` |
| Baza danych | MySQL + `github.com/go-sql-driver/mysql` + `github.com/jmoiron/sqlx` |
| Cron (harmonogram) | `github.com/robfig/cron/v3` |
| Frontend | Vanilla HTML5 + CSS + JavaScript + jQuery 3.7.1 (bez build stepu) |
| State (frontend) | polling GET + jQuery Ajax; brak zewnętrznego state managera |
| Docker | Wieloetapowy build: Go -> Alpine (UI embedowane w binarce) |

---

## 7. Frontend – komponenty

| Komponent | Funkcjonalność |
| :--- | :--- |
| **Dashboard** | Wizualny widok zbiornika: temp góra/dół, diody statusu, temperatura zadana kotła, przekaźnik HP. Gradient wypełnienia łączy kolory obu czujników, a markery pokazują obie temperatury. Auto-odświeżanie statusu co 12 s, reguł/configu co 60 s. Przy `offline` wszystkie karty są odbarwione i przygaszone. |
| **BoilerControl** | Manualny request temperatury kotła (25/35/45/55/65/75 °C / OFF). Przyciski są komendami i nie podświetlają się na podstawie live outputu; `outputTemperature` jest pokazywane osobno jako wartość rampująca. |
| **HeatPumpControl** | Toggle switch ON/OFF pompy ciepła. |
| **RulesManager** | Tabela reguł z przełącznikami (enable/disable) + kolumna statusu (active). Ikona `i` przy każdej regule otwiera tooltip z opisem, stanem domyślnym, warunkami aktywacji/wyłączenia oraz bieżącymi wartościami configu. |
| **ConfigEditor** | Zakładki nazwane regułami (`MIN_TEMPERATURE`, `HIGH_PRODUCTION_YIELD`, …), kontekst `Used by rule …` z ikoną `i`, pola formularza i walidacja. `DISPLAY` jest oznaczone jako grupa bez reguły automatyki. |
| **EnergyMeter** | Aktualna moc z licznika (W), kolor zależny od importu/eksportu. |
| **ScheduleEditor** | Formularz dodawania/edycji harmonogramu: tryb cykliczny (cron) lub jednorazowy, wybór akcji (boiler/HP/reguły/config), lista zapisanych harmonogramów z przełącznikiem enabled/disabled. |

> Faza C dostarcza Dashboard, BoilerControl, HeatPumpControl, RulesManager,
> ConfigEditor i EnergyMeter w jednym widoku (`ui/index.html`). ScheduleEditor
> dochodzi w Fazie D razem z API harmonogramu.

- `offline` (brak połączenia z GoWater) nadpisuje badge świeżości na `offline`
  i odbarwia wszystkie karty; wiek danych jest liczony lokalnie co sekundę,
  więc `last update 3m 12s ago` nadal rośnie.
- `waiting` (503 — brak pierwszych danych) nie jest traktowane jako `offline`.

---

## 8. Harmonogram (scheduler)

Silnik harmonogramu zadań z obsługą dwóch typów wyzwalaczy: **cyklicznego**
(cron) i **jednorazowego** (datetime). Dane przechowywane w **MySQL**.

### 8.1 Model danych (tabela `schedules`)

```sql
CREATE TABLE IF NOT EXISTS schedules (
    id           BIGINT AUTO_INCREMENT PRIMARY KEY,
    name         VARCHAR(255) NOT NULL,             -- "Legionella piątek"
    trigger_type ENUM('cron', 'once') NOT NULL,
    cron_expr    VARCHAR(100),                      -- "0 14 * * 5"
    run_at       DATETIME,                          -- dla once: "2026-06-15 11:00:00"
    timezone     VARCHAR(50) DEFAULT 'Europe/Warsaw',
    action_type  VARCHAR(50) NOT NULL,              -- set_boiler | toggle_heatpump | ...
    payload      JSON NOT NULL,                     -- parametry akcji
    enabled      TINYINT(1) DEFAULT 1,
    last_run_at  DATETIME,
    next_run_at  DATETIME,                          -- wyliczane przy zapisie/wykonaniu
    created_at   DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at   DATETIME DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
    INDEX idx_enabled_next (enabled, next_run_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
```

### 8.2 Przepływ

```
┌─ MySQL: schedules ────────────────────────────────────────┐
│ SELECT * WHERE enabled=1 AND next_run_at <= NOW()         │
└──────────────────────────┬────────────────────────────────┘
                           │ co 60 s (ticker)
                           ▼
┌─ scheduler.Scheduler ─────────────────────────────────────┐
│ 1. Pobiera dojrzałe wpisy                                 │
│ 2. Dla każdego:                                           │
│    - jeśli once → wykonaj akcję, ustaw enabled=0          │
│    - jeśli cron → wykonaj akcję, przelicz next_run_at     │
│ 3. Aktualizuje last_run_at, next_run_at                   │
└──────────────────────────┬────────────────────────────────┘
                           │
                           ▼
┌─ scheduler.Executor ──────────────────────────────────────┐
│ grpc.Client.SetBoiler / ToggleHeatPump / SetRules / ...   │
└───────────────────────────────────────────────────────────┘
                           │
                           ▼
                    gRPCModbusAdapter → ESP32
```

### 8.3 Uwagi implementacyjne

- Ewaluacja wyrażeń cron: **`github.com/robfig/cron/v3`** (standardowe
  5-polowe wyrażenia); dla trybu `once` — porównanie `time.Now()` z `run_at`.
- Strefa czasowa per harmonogram (`timezone`), domyślnie `Europe/Warsaw`.
- Akcja `once` po wykonaniu ma ustawiane `enabled = 0` (nie usuwa się sama).
- `next_run_at` wyliczane przy zapisie i po każdym wykonaniu (dla cron).
- Scheduler używa tego samego `grpc.Client`, co REST API — niezależna ścieżka
  wywołań komend do ESP32.

---

## 9. Kolejność implementacji

| Etap | Co | Zależności |
| :--- | :--- | :--- |
| **0** | `internal/db/db.go` + `migrations/001_create_schedules.sql` – MySQL, tabela | — |
| **1** | `internal/grpc/client.go` – wrapper nad SDK gRPC | — |
| **2** | `internal/models/watertank.go` – modele (status, rules, config) | — |
| **3** | `internal/service/tank_service.go` – cache + logika; refaktor `devices_status_reader.go` | 1, 2 |
| **4** | `internal/metrics/metrics.go` – metryki | 2, 3 |
| **5** | `internal/api/` – REST API (watertank + energy) | 1, 2, 3 |
| **6** | `internal/scheduler/` – modele, store, executor, scheduler | 0, 1 |
| **7** | `internal/api/` – handlery `/api/schedules` (CRUD + toggle) | 6 |
| **8** | `cmd/server/main.go` – integracja całości | 0–7 |
| **9** | `ui/` – frontend vanilla (HTML/CSS/JS + jQuery, polling, embed.FS) | 5, 7 |
| **10** | `Dockerfile` – build wieloetapowy z frontendem + embed | 8, 9 |

---

## 10. Uwagi i ograniczenia

- **Adapter nie jest modyfikowany.** Rejestry 4 (boiler progress) i 5 (heat pump
  requests) nie są obecnie wystawiane przez `gRPCModbusAdapter`; świadomie
  pomijamy je w tym zakresie.
- **Harmonogram w MySQL.** Połączenie konfigurowane DSN-em (szczegóły połączenia
  do ustalenia). Scheduler odpytuje bazę co 60 s (ticker) i wykonuje dojrzałe
  wpisy; tryb `once` po wykonaniu ustawia `enabled = 0`.
- **Reguły scalane po `id`** z dwóch niezależnych źródeł (`ACTIVE_RULES`,
  `ENABLED_RULES`), subskrybowanych co 10 min.
- **Konfiguracja** (`GET /api/v1/watertank/config`) jest cache'owana ze strumienia
  (5 grup, domyślnie co 10 min); `POST /config/reset` odświeża cache w tle.
- **UI** serwowane z tego samego procesu Go (`embed.FS`, bez build stepu) →
  prostszy deployment, jeden kontener Dockera.
- **Setpoint kotła** (`watertank_requested_temperature_celsius`) czytany z
  rejestru 2 – to live output kontrolera, nie echo komendy. Wartość rampuje
  w stronę targetu (0.2 °C/s) i wraca do 90 °C po anulowaniu requestu.
  Dlatego UI nie podświetla przycisków setpointu na podstawie tej wartości.
