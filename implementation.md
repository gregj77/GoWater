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
| Odczyt statusu zbiornika (`WATER_TANK_STATUS`) | ✅ |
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
│   ├── scheduler/                          # silnik harmonogramu
│   │   ├── models.go                       # Schedule, Trigger, Action
│   │   ├── trigger.go                      # cron/once -> następne uruchomienie
│   │   ├── store.go                        # jeden plik JSON per harmonogram
│   │   ├── executor.go                     # wykonuje akcje -> TankCommander
│   │   └── scheduler.go                    # główna pętla (ticker)
│   └── api/
│       ├── router.go                       # 🆕 router (chi) + CORS
│       ├── handler.go                      # 🆕 handlery HTTP
│       ├── schedules.go                    # CRUD harmonogramów (JSON)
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
| 1 | `GET` | `/api/v1/watertank/status` | `WATER_TANK_STATUS` | 60 s |
| 2 | `GET` | `/api/v1/watertank/rules` | `WATER_TANK_RULE_STATE` (odczyt na żądanie) | on demand |
| 3 | `GET` | `/api/v1/watertank/config` | 7× config read (strumień) | 10 min |
| 4 | `GET` | `/api/v1/energy/current` | `CURRENT_POWER` | 45 s |
| 5 | `GET` | `/api/v1/energy/history` | `CURRENT_POWER` (bufor pierścieniowy 512 próbek w pamięci) | 45 s |

**Format `/api/v1/watertank/rules`** – jedna lista z `WATER_TANK_RULE_STATE` (running + enabled + stan cyklu życia, odczyt na żądanie):

```json
{
  "rules": [
    {"id": 1,  "name": "MIN_TEMPERATURE",       "isActive": true,  "isEnabled": true,  "state": "RUNNING"},
    {"id": 2,  "name": "HIGH_PRODUCTION_YIELD",  "isActive": false, "isEnabled": true,  "state": "IDLE"},
    {"id": 4,  "name": "HOT_WATER_BOOST",        "isActive": false, "isEnabled": false, "state": "DISABLED"},
    {"id": 8,  "name": "LEGIONELLA",             "isActive": false, "isEnabled": false, "state": "DISABLED"},
    {"id": 16, "name": "LOW_TEMPERATURE_BOOST",  "isActive": true,  "isEnabled": true,  "state": "RUNNING"},
    {"id": 32, "name": "HEAT_PUMP_CONTROL",      "isActive": true,  "isEnabled": true,  "state": "RUNNING"},
    {"id": 64, "name": "BOILER_CONTROL",         "isActive": true,  "isEnabled": true,  "state": "RUNNING"}
  ],
  "meta": { "updatedAt": "2026-12-06T18:00:00Z", "ageSeconds": 0, "freshness": "fresh" }
}
```

- `isActive` = bit w masce running (`runningRulesMask`, rejestr 6),
- `isEnabled` = bit w masce enabled (`enabledRulesMask`, rejestr 7),
- `state` = stan cyklu życia reguły z `WATER_TANK_RULE_STATE` (`RUNNING`/`IDLE`/`COMPLETED`/`TRIPPED`/`DISABLED`),
- `id` to bit reguły (`bit5` = HeatPumpControl = `32`, `bit6` = BoilerControl = `64`),
- reguły **nie są strumieniowane**: `GET /rules` wykonuje jednorazowy odczyt `WATER_TANK_RULE_STATE` (adapter pytany tylko na żądanie / przyciskiem Refresh w UI).

### 3.2 Endpointy sterowania (POST/PUT)

Wszystkie zapisy są synchroniczne względem adaptera (cmd `WriteDeviceCommand`
zwraca `success`). Sukces: `204 No Content`. Błędy: RFC 9457
`application/problem+json` (`422` walidacja, `404` nieznana reguła,
`503` brak cache reguł / adapter niedostępny, `504` timeout, `502` odrzucenie).

| # | Metoda | Ścieżka | Body | Efekt |
| :--- | :--- | :--- | :--- | :--- |
| 5 | `PUT` | `/api/v1/watertank/rules/{name}` | `{"enabled": true}` | Włącza/wyłącza jedną regułę; dla reguł one-shot `enabled:true` dodatkowo wysyła `TRIGGER_WATER_TANK_RULES` (maska liczona z cache) |
| 6 | `PUT` | `/api/v1/watertank/config` | `{"group": "minTemp", "param": "target", "value": 55}` | Zapisuje parametr |
| 7 | `POST` | `/api/v1/watertank/config/reset` | `{"mask": 65535}` | Resetuje konfigurację |
| 8 | `POST` | `/api/v1/energy/balance` | `{"watts": -700}` | Wysyła bilans energii |
| 9 | `PUT` | `/api/v1/watertank/debug` | `{"potStep": 100, "relay": true}` | Debug override: zapisuje rej. 256/257 i ustawia politykę na wyłącznie `DEBUG_OVERRIDE` (wszystkie pozostałe reguły wyłączone) |
| 10 | `DELETE` | `/api/v1/watertank/debug` | — | Zwolnienie debug override; przywraca reguły włączone przed przejęciem |

Uwagi:
- `Name` reguły jest case-insensitive (np. `legionella` → `LEGIONELLA`).
- Dla `HOT_WATER_BOOST` i `LEGIONELLA` (one-shot, `bit2`/`bit3`) `{"enabled":true}`
  wysyła najpierw `UPDATE_WATER_TANK_RULES` (polityka), a potem
  `TRIGGER_WATER_TANK_RULES` z maską zawierającą **tylko tę regułę** – powtórzenie
  samej maski nie restartuje reguły, bo `Completed`/`Idle` zostaje zatrzaśnięte
  (`CMD_SET_RULES_MASK` nie rusza reguły, która jest już w stanie docelowym).
  `{"enabled":false}` usuwa bit z polityki i wyłącza regułę; UI używa przycisków
  Run/Stop zamiast checkboxa.
- `PUT /rules/{name}` wymaga wypełnionego cache reguł; przy braku cache → `503`.
- Po sukcesie cache jest aktualizowany optymalistycznie (bez zmiany znacznika
  świeżości); jeśli w międzyczasie strumień odświeży dane, świeższy odczyt
  wygrywa i optymistyczna wartość jest odrzucana.
- `ResetConfig` uruchamia w tle pełny odczyt configu, żeby nie czekać do
  następnego interwału strumienia.
- Nieznana trasa → `404`, zła metoda → `405`; oba jako `application/problem+json`.

### 3.3 Infrastruktura (już istnieje)

| # | Metoda | Ścieżka | Opis |
| :--- | :--- | :--- | :--- |
| 11 | `GET` | `/health` | Health check |
| 12 | `GET` | `/metrics` | Prometheus |

### 3.4 Boiler i pompa ciepła (tylko odczyt)

`WATER_TANK_STATUS` (rejestry 0-5) niesie pełny stan aktuatorów:

- `status.boiler.setpoint` — zagregowany request do pieca (najwyższa z aktywnych
  temperatur żądań, `90` = brak requestu),
- `status.boiler.givenToBoiler` — temperatura, którą kontroler (emulowany NTC,
  MCP41010) aktualnie podaje do pieca gazowego; `90` = idle/OFF. Wartość rampuje
  w stronę targetu (0.2 °C/s) i wraca do 90 po anulowaniu requestu,
- `status.heatPump.relayOn` — stan przekaźnika pompy ciepła,
- `status.heatPump.requestCount` — liczba reguł requestujących pompę,
- `status.heatingProgress` — postęp grzania 0-100%, `-1` gdy ostatni cykl kończył
  się bezpiecznym stopem.

GoWater nie wystawia manualnego `PUT /boiler` ani `PUT /heatpump` — aktuatorem
sterują reguły (`BOILER_CONTROL` = `1<<6`, `HEAT_PUMP_CONTROL` = `1<<5`) i reguły
requestujące temperaturę.

### 3.5 Dostępne nazwy reguł (dla PUT /rules/{name})

`MIN_TEMPERATURE`, `HIGH_PRODUCTION_YIELD`, `HOT_WATER_BOOST`, `LEGIONELLA`,
`LOW_TEMPERATURE_BOOST`, `HEAT_PUMP_CONTROL`, `BOILER_CONTROL`.

> `DEBUG_OVERRIDE` (bit 7) nie jest regułą automatyki i świadomie **nie** występuje w tej
> liście ani w tabeli reguł — steruje nią dedykowany endpoint `PUT`/`DELETE
> /api/v1/watertank/debug`.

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
| `hotWaterBoost` | `target` | `hotWaterBoostTarget` | 0–90 |
| `system` | `topSensorOffset`, `bottomSensorOffset` | `systemTopSensorOffset`, `systemBottomSensorOffset` | -32768–32767 |
| `system` | `logLevel` | `systemLogLevel` | 0–6 |
| `debug` | `potStep` | `debugPotStep` | 0–255 (rej. 256; tylko gdy aktywny `DEBUG_OVERRIDE`) |
| `debug` | `relay` | `debugRelayState` | 0–1 (rej. 257; tylko gdy aktywny `DEBUG_OVERRIDE`) |

Walidacja zakresów jest w Go (`models.ConfigParamSpec`), a nie w UI/adapterze.

W UI zakładki konfiguracji są nazwane regułami: `minTemp` → `MIN_TEMPERATURE`,
`highProd` → `HIGH_PRODUCTION_YIELD`, `hotWaterBoost` → `HOT_WATER_BOOST`,
`lowTempBoost` → `LOW_TEMPERATURE_BOOST`, `boiler` → `BOILER_CONTROL`;
`display` → `DISPLAY` i `system` → `SYSTEM` (grupy bez reguły automatyki).
Tooltip reguły pokazuje bieżące wartości parametrów z cache configu.

### 3.7 Maska resetu konfiguracji (dla POST /config/reset)

Bity grup configu (`CMD_CLEAR_CONFIG`, `communication_interface.md` §4.7):
`bit0` = MinTemp, `bit1` = HighProd, `bit2` = HotWaterBoost, `bit4` = LowTempBoost,
`bit6` = BoilerControl. `0x0057` = wszystkie dostępne grupy.

`Legionella` nie ma grupy configu (bit `3` nie istnieje), a grupa systemowa
(`bit16`, obejmująca `DISPLAY` 328-331 i `SYSTEM` 332-334) jest nieosiągalna:
adapter wysyła 16-bitową maskę (`WriteClearConfigRuleArgs`), więc bit 16 nie
dociera do kontrolera.

### 3.8 Endpointy harmonogramu (scheduler)

| # | Metoda | Ścieżka | Body | Efekt |
| :--- | :--- | :--- | :--- | :--- |
| 13 | `GET` | `/api/v1/schedules` | — | Lista harmonogramów + `nextRun`; `dir` = katalog plików |
| 14 | `POST` | `/api/v1/schedules` | obiekt harmonogramu | Tworzy plik `<id>.json` (201) |
| 15 | `PUT` | `/api/v1/schedules/{id}` | obiekt harmonogramu | Nadpisuje `<id>.json` (200) |
| 16 | `DELETE` | `/api/v1/schedules/{id}` | — | Usuwa plik (204) |

**Format harmonogramu** — `id` to nazwa pliku w `GOWATER_SCHEDULES_DIR`:

```json
{
  "id": "legionella-friday",
  "name": "Legionella piątek",
  "trigger": {
    "type": "cron",
    "expr": "0 14 * * 5",
    "timezone": "Europe/Warsaw"
  },
  "action": { "type": "set_rule", "rule": "LEGIONELLA", "enabled": true },
  "lastRun": "2026-06-19T12:00:00Z"
}
```

`lastRun` wypełnia scheduler, a `nextRun` jest dorzucane przy odczycie (nigdy nie
trafia do pliku). `id` w treści pliku jest ignorowane — wygrywa nazwa pliku.

**Typy wyzwalaczy (`trigger.type`):**

| Wartość | Pola | Znaczenie |
| :--- | :--- | :--- |
| `cron` | `expr`, `timezone` | Cykliczny (wyrażenie cron, 5 pól; domyślna strefa `Europe/Warsaw`) |
| `once` | `at` (RFC3339) | Jednorazowy (konkretna data i godzina) |

**Typy akcji (`action.type`):**

| `action.type` | Pola | Efekt |
| :--- | :--- | :--- |
| `set_rule` | `rule`, `enabled` (bool) | `TankCommander.SetRuleEnabled` — włącza/wyłącza regułę (one-shot dodatkowo triggeruje) |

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
| `watertank_heat_pump_request_count` | — | rejestr 5 (`status.heatPump.requestCount`) | Liczba reguł requestujących pompę ciepła |
| `watertank_boiler_setpoint_celsius` | — | rejestr 3 high byte (`status.boiler.setpoint`) | Zagregowany setpoint pieca gazowego; `90` = brak requestu |
| `watertank_boiler_given_temperature_celsius` | — | rejestr 3 low byte (`status.boiler.givenToBoiler`) | Temperatura NTC podawana do pieca (live output MCP41010); `90` = idle/OFF |
| `watertank_heating_progress_percent` | — | rejestr 4 (`status.heatingProgress`) | Postęp grzania `0`-`100` (%); `-1` = bezpieczny stop |
| `watertank_rule_active` | `rule_id`, `rule_name` | `WATER_TANK_RULE_STATE` (runningRulesMask, rejestr 6) | Czy reguła jest aktywna (`0`/`1`) |
| `watertank_rule_enabled` | `rule_id`, `rule_name` | `WATER_TANK_RULE_STATE` (enabledRulesMask, rejestr 7) | Czy reguła jest włączona (`0`/`1`) |

**Uwaga:** `watertank_boiler_setpoint_celsius` i
`watertank_boiler_given_temperature_celsius` pochodzą z rejestru 3
(`WATER_TANK_STATUS`, high/low byte). MCP41010 emuluje czujnik NTC, więc
`givenToBoiler` reprezentuje temperaturę, którą ESP32 aktualnie wystawia na
potencjometrze (live output pieca gazowego, z uwzględnieniem rampingu
`BoilerControlRule`); `setpoint` to najwyższe z żądań. `heatPump.requestCount`
i `heatingProgress` pochodzą z rejestrów 5 i 4.

**Kontrakt:** `WATER_TANK_STATUS` zwraca `boiler.{setpoint, givenToBoiler}`,
`heatPump.{relayOn, requestCount}` oraz `heatingProgress` (bez
`boiler.outputTemperature` z poprzedniej wersji API). GoWater nie utrzymuje
fallbacku dla starego kształtu.

Metryki domenowe aktualizowane są przy każdym odświeżeniu cache:
- temperatury/boiler – co ~60 s,
- reguły – przy każdym odczycie na żądanie (`GET /rules`).

---

## 5. Zmiany w istniejącym kodzie

| Plik | Zmiana |
| :--- | :--- |
| `models/watertank.go` | Model `RuleStatus` (`isActive` + `isEnabled` + `state`); dekoder `RuleStateResponse` (`WATER_TANK_RULE_STATE`); `WaterTankStatus` bez pola `rules`; model `WaterTankConfig` |
| `devices_status_reader.go` | Subskrypcja `WATER_TANK_STATUS` (60 s) + grupy config; reguły **nie są strumieniowane** (odczyt `WATER_TANK_RULE_STATE` na żądanie w `TankCommander.RefreshRules`) |
| `water_tank_controller.go` | Forwarduje bilans energii z tickerem (interwał = energy): przy ciszy wysyła neutralne `0 W` przez 5 kolejnych interwałów, potem przestaje; każdy odczyt resetuje licznik |
| `cmd/server/main.go` | Integracja: `grpc.Client`, `TankService`, REST router, rejestracja metryk |
| `Dockerfile` | Build Go (UI jest embedowane przez `embed.FS`, bez etapu Node), `VERSION` przez `-ldflags`; obraz publikowany do Docker Hub krokami w `.github/workflows/go-ci.yml` |

### Nowe moduły

| Plik | Zawartość |
| :--- | :--- |
| `internal/grpc/client.go` | Wrapper nad SDK: `GetStatus`, `GetEnergy`, `GetRules`, `GetConfig`, `SetRules`, `TriggerRules`, `CancelRules`, `WriteConfig`, `ResetConfig`, `NotifyEnergy` |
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
| **Dashboard** | Wizualny widok zbiornika: temp góra/dół, diody statusu, live boiler output, przekaźnik HP. Gradient wypełnienia łączy kolory obu czujników, a markery pokazują obie temperatury. Auto-odświeżanie statusu co 12 s, reguł/configu co 60 s. Przy `offline` wszystkie karty są odbarwione i przygaszone. |
| **RulesManager** | Tabela reguł: checkbox enable/disable dla **wszystkich** reguł (także `one-shot`, które mają tylko etykietę `one-shot`), kolumna stanu (`Running`/`Idle`/`Completed`/`Tripped`/`Disabled`) z `WATER_TANK_RULE_STATE`. Reguły ładują się przy pierwszym wejściu, po kliknięciu górnego **Refresh** oraz po zmianie reguły/configu (bez auto-pollingu); pod licznikiem `x/y enabled` widnieje znacznik czasu ostatniego odświeżenia. Ikona `i` otwiera tooltip reguły, a **ikona koła zębatego** rozwija wiersz z parametrami (edycja inline, przycisk `Save`). |
| **ControllerSettings** | Zwijana karta **Controller settings** (`<details>`, domyślnie schowana) dla grup bez reguły automatyki: **Local display thresholds** (`DISPLAY`) i **Sensor calibration & diagnostics** (`SYSTEM`), + panel resetu. Parametry przypisane do reguł edytuje się bezpośrednio w tabeli reguł (ikona koła zębatego). |
| **EnergyMeter** | Aktualna moc z licznika (W) + wskaźnik liniowy: pasek **zawsze startuje od lewej krawędzi**, a jego **koniec** pokazuje bilans na skali `−8000 W (lewa krawędź) … 0 W (środek, niebieski znacznik) … +11000 W (prawa krawędź)` — **import wydłuża pasek, produkcja skraca**. Część od lewej do środka jest **zielona**, nadwyżka importu przechodzi gradientem w **czerwony**, a podział zielony/czerwony zawsze wypada dokładnie na znaczniku zera. Wartość `0` jest neutralna (niebieska liczba, badge `idle`). Pod wartością wykres historii na `<canvas>`: oś X to rzeczywiste czasy próbek (`at` z `/energy/history`), oś Y w watach — **ujemne = produkcja (eksport, zielone), dodatnie = import (czerwone)**, linia zera zawsze w zakresie. Bufor trzyma ostatnie **512** punktów (`capacity` z API), nowszy odczyt z `/energy/current` jest dorysowywany od razu, a tooltip po najechaniu pokazuje czas, wartość i kierunek. |
| **ScheduleEditor** | Zwijana karta **Schedules** na samym dole (`<details>`, domyślnie schowana). Tabela harmonogramów: nazwa + `id` (nazwa pliku), trigger (`cron` ze strefą lub `once` z datą), najbliższe uruchomienie (`nextRun` z API; dla zużytej jednorazówki `ran …`/`expired`) oraz przyciski `Edit`/`Delete`. `New schedule` otwiera formularz (id, nazwa, typ triggera, wyrażenie cron + strefa z tooltipem przykładów, data/godzina dla `once`, reguła, akcja enable/disable reguły). Brak pola enabled — harmonogram działa, dopóki istnieje jego plik. Kartę odświeża tani poll co 60 s (odczyt katalogu, bez ruchu do adaptera), a gdy pojawi się nowy `lastRun`, UI pokazuje toast i odświeża tabelę reguł. |

> Wszystkie karty — Dashboard, RulesManager, ConfigEditor, EnergyMeter i
> ScheduleEditor — są w jednym widoku (`ui/index.html`); karta harmonogramów jest
> zwinięta i rozmawia z `/api/v1/schedules`.

- `offline` (brak połączenia z GoWater) nadpisuje badge świeżości na `offline`
  i odbarwia wszystkie karty; wiek danych jest liczony lokalnie co sekundę,
  więc `last update 3m 12s ago` nadal rośnie.
- `waiting` (503 — brak pierwszych danych) nie jest traktowane jako `offline`.

---

## 8. Harmonogram (scheduler)

Silnik harmonogramu zadań z obsługą dwóch typów wyzwalaczy: **cyklicznego**
(cron) i **jednorazowego** (datetime). **Bez bazy danych** — harmonogramy to
**jeden plik JSON per zadanie** w katalogu `GOWATER_SCHEDULES_DIR`, dzięki czemu
przetrwają restart (wolumen na hoście), są edytowalne ręcznie i wersjonowalne
w gicie.

### 8.1 Model danych (plik `<id>.json`)

```json
{
  "id": "min-temp-autumn",
  "name": "MIN_TEMPERATURE — sezon grzewczy",
  "trigger": { "type": "cron", "expr": "0 0 15 10 *", "timezone": "Europe/Warsaw" },
  "action":  { "type": "set_rule", "rule": "MIN_TEMPERATURE", "enabled": true },
  "lastRun": null
}
```

- `id` = nazwa pliku (`^[a-z0-9][a-z0-9._-]{0,63}$`); wartość w treści pliku
  nigdy nie wygrywa z nazwą pliku.
- Brak pola `enabled`: harmonogram działa, dopóki istnieje jego plik —
  zatrzymanie = usunięcie wpisu.
- Zapis jest **atomowy** (plik tymczasowy + `rename`), więc wolumen nigdy nie
  zobaczy połowy pliku.
- `nextRun` jest wyliczane przy odczycie i **nie jest** zapisywane.

### 8.2 Przepływ

```
┌─ GOWATER_SCHEDULES_DIR (wolumen) ─────────────────────────┐
│ <id>.json — jeden plik JSON per harmonogram               │
└──────────────────────────┬────────────────────────────────┘
                           │ os.ReadDir co tick (30 s)
                           ▼
┌─ scheduler.Scheduler.Evaluate(from, to) ──────────────────┐
│ dla każdego enabled:                                      │
│   next := Trigger.Next(cursor)   (cron: robfig/cron/v3)   │
│   jeśli next ∈ (from, to] → wykonaj akcję, cursor = next   │
│   once → najwyżej raz (Next po terminie zwraca zero)      │
│   lastRun zapisany atomowo, tylko gdy coś się zmieniło     │
└──────────────────────────┬────────────────────────────────┘
                           │
                           ▼
┌─ scheduler.Executor ──────────────────────────────────────┐
│ TankCommander.SetRuleEnabled(rule, enabled)                │
└───────────────────────────────────────────────────────────┘
                           │
                           ▼
                    gRPCModbusAdapter → ESP32
```

### 8.3 Uwagi implementacyjne

- Ewaluacja wyrażeń cron: **`github.com/robfig/cron/v3`** — standardowe 5 pól
  (minuta godzina dzień miesiąc dzień-tygodnia) plus deskryptory (`@daily`);
  tryb `once` to porównanie bezwzględnego czasu (RFC3339).
- Strefa czasowa per harmonogram (`timezone`), domyślnie `Europe/Warsaw`.
  Biblioteka liczy aktywacje w tej strefie, ale zwraca wynik jako instant w
  strefie argumentu `after`, więc porównania są odporne na DST.
- Scheduler ewaluuje **okno** `(poprzedni tick, bieżący tick]`: zaległe
  uruchomienia po restarcie **nie są odtwarzane**, a jedno okno odpala zadanie
  maksymalnie raz na wystąpienie (limit 5 na tick).
- `once` odpala się najwyżej raz: po swoim terminie `Next` zwraca czas zerowy, więc
  kolejne ticki nic nie robią, a `lastRun` zostaje jako ślad. Jednorazówka, której
  termin minął podczas postoju, jest pomijana (jednorazowy log `WARN`) — nigdy nie
  odpala się spóźniona.
- Akcja, która **się nie powiodła** (adapter padł lub odrzucił zapis), jest
  ponawiana na kolejnych tickach (do ~10 prób), zanim wystąpienie zostanie
  porzucone z logiem `WARN` — krótka awaria adaptera nie gubi harmonogramu.
  Wystąpienie „wisi" tylko w pamięci procesu, więc restart czyści kolejkę.
- Zapis **nowej** jednorazówki z terminem w przeszłości jest odrzucany (`422`,
  `trigger.at: must be in the future`) — taka reguła nigdy by się nie odpaliła.
  Edycja już zużytej jednorazówki (`lastRun` ustawione) jest dozwolona.
- Logi schedulera (poziom `INFO`/`WARN`): `scheduler started` (`dir`, `tick`) przy
  starcie, `scheduled action executed` (`id`, `rule`, `enabled`, `firedAt`) po
  udanej akcji, `scheduled action failed; will retry`, `giving up on a scheduled
  action that keeps failing`, `one-shot schedule missed; it will not run` oraz
  `invalid schedule trigger` (raz na proces, bez spamu co tick). Znacznik czasu
  linii to moment zauważenia przez tick (do jednego ticku później), a `firedAt` to
  dokładny termin wystąpienia.
- Wykonanie idzie przez ten sam `TankCommander`, co REST API (jedna walidacja i
  spójność cache); wynik trafia do `watertank_scheduler_executed_total` /
  `watertank_scheduler_errors_total`.
- Strefy czasowe: `tzdata` jest instalowane w `Dockerfile`, więc
  `time.LoadLocation("Europe/Warsaw")` działa również w Alpine.

---

## 9. Kolejność implementacji

| Etap | Co | Zależności |
| :--- | :--- | :--- |
| **0** | `internal/grpc/client.go` – wrapper nad SDK gRPC | — |
| **1** | `internal/models/watertank.go` – modele (status, rules, config) | — |
| **2** | `internal/service/tank_service.go` – cache + logika; refaktor `devices_status_reader.go` | 0, 1 |
| **3** | `internal/metrics/metrics.go` – metryki | 1, 2 |
| **4** | `internal/api/` – REST API (watertank + energy) | 0, 1, 2 |
| **5** | `internal/scheduler/` – modele, trigger, store (JSON), executor, scheduler | 0 |
| **6** | `internal/api/schedules.go` – handlery `/api/v1/schedules` (CRUD + toggle) | 5 |
| **7** | `cmd/server/main.go` – integracja całości | 0–6 |
| **8** | `ui/` – frontend vanilla (HTML/CSS/JS + jQuery, embed.FS) | 4, 6 |
| **9** | `Dockerfile` – build wieloetapowy z embedowanym UI | 7, 8 |

---

## 10. Uwagi i ograniczenia

- **Adapter wystawia regułę debug i jej parametry (bez zmian protobuf).** Kontroler
  (firmware ESP32) ma ręczną regułę `DebugRule` (bit 7 = `0x80`). Adapter mapuje ją
  jako `RuleType.DEBUG_OVERRIDE` (widoczną w `WATER_TANK_RULE_MASKS` /
  `WATER_TANK_RULE_STATE`) oraz dodaje parametry `debugPotStep` (rej. 256) i
  `debugRelayState` (rej. 257) do `WRITE_WATER_TANK_CFG`. Nie dodano nowych
  funkcji/komend proto, więc SDK Go nie wymaga regeneracji. GoWater steruje
  regułą przez dedykowane `PUT` / `DELETE /api/v1/watertank/debug` (maska z tylko
  bitem 7), a nie przez tabelę reguł (reguła jest z niej ukryta).
- **Postęp grzania i liczba żądań pompy** (`heatingProgress`,
  `heatPump.requestCount`) są dostępne w `WATER_TANK_STATUS`.
- **Harmonogram na plikach.** Jeden plik JSON per zadanie w katalogu z
  `GOWATER_SCHEDULES_DIR` (zapisy atomowe; `nextRun` liczone przy odczycie i nie
  zapisywane). Scheduler ewaluuje okno `(poprzedni tick, bieżący tick]` co
  `GOWATER_SCHEDULER_TICK`, więc po restarcie zaległe uruchomienia nie są
  odtwarzane, a tryb `once` po wykonaniu ustawia `enabled = false`.
- **Reguły** czytane jedną ramką na żądanie (`WATER_TANK_RULE_STATE`: running +
  enabled masks oraz stan cyklu życia, rejestry 6-23); brak stałej subskrypcji –
  UI pobiera stan przyciskiem Refresh.
- **Konfiguracja** (`GET /api/v1/watertank/config`) jest cache'owana ze strumienia
  (5 grup, domyślnie co 10 min); `POST /config/reset` odświeża cache w tle.
- **UI** serwowane z tego samego procesu Go (`embed.FS`, bez build stepu) →
  prostszy deployment, jeden kontener Dockera.
- **Boiler output** (`watertank_boiler_given_temperature_celsius`) czytany z
  rejestru 3 (low byte, `boiler.givenToBoiler`) – to live output kontrolera, nie
  echo komendy. Wartość rampuje w stronę targetu (0.2 °C/s) i wraca do 90 °C po
  anulowaniu requestu. GoWater nie wystawia manualnego sterowania boilerem.
