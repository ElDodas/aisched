# TASKS.md

Tareas pendientes, prioridades y dependencias.

Las tareas están redactadas para delegarse en Codex, con criterios de aceptación
verificables. Contexto obligatorio antes de empezar cualquiera:
[`ARCHITECTURE.md`](ARCHITECTURE.md) y [`AGENTS.md`](AGENTS.md).

Convención de identificadores: `F<fase>-<n>`. Estado: `bloqueada` · `lista` ·
`en curso` · `en revisión` · `hecha`.

---

## Decisiones resueltas (2026-12-02)

| Punto | Resolución |
|---|---|
| Documento de partida | No existe; el roadmap de la conversación es la fuente única |
| "Quota Burn for T3" | `Nejilu/quota-burn-for-t3` |
| "CQ" | Sin identificar, cerrado como no aplicable |
| ADR-001 · arquitectura | Aplicación independiente con clientes nativos. **CodexBar no se instala** |
| ADR-002 · optimizador | Heurística en el MVP; OR-Tools se reevalúa en la Fase 4 |
| ADR-003 · lenguaje | **Go 1.23+** |
| Lectura en vivo de los endpoints de Codex | Autorizada y realizada; esquemas en `RESEARCH.md` §2.1 |
| Snapshot de `claude-hud` | Activado en `~/.claude/claude-hud.json` |
| Repositorio git | Creado, rama `main` |

## Bloqueantes abiertos (usuario)

| ID | Decisión | Bloquea |
|---|---|---|
| D-1 | Autorizar la lectura del Keychain (`Claude Code-credentials`) para obtener los reinicios extraordinarios de Claude, que no están en el snapshot del *statusline* | F1-5 |
| D-2 | Definir la disponibilidad personal: cuántas ventanas de 5 h puedes atender por día y en qué franjas | F2-2 (el cálculo del último arranque útil es teórico sin este dato) |
| D-3 | Antelación de los avisos: tres días fijos o escalonado 7/3/1 días | F2-3 |

---

## Fase 0 — Investigación y reutilización · hecha

| ID | Tarea | Estado |
|---|---|---|
| F0-1 | Investigar los repositorios referenciados | hecha |
| F0-2 | Comprobar los mecanismos reales de cuota y reinicios | hecha |
| F0-3 | Identificar las limitaciones técnicas de cada proveedor | hecha |
| F0-4 | Generar `RESEARCH.md` | hecha |
| F0-5 | Definir la arquitectura mínima viable y las alternativas | hecha |
| F0-6 | Preparar las tareas de implementación | hecha |
| F0-7 | Verificación en vivo de los endpoints de Codex | hecha |
| F0-8 | Identificar "Quota Burn for T3" y "CQ" | hecha (CQ no aplicable) |

---

## Fase 1 — Monitorización

Objetivo: conocer en cualquier momento el estado real de cuota y el inventario de
reinicios de ambos proveedores, con procedencia y antigüedad explícitas, y acumular
histórico.

### F1-1 · Esqueleto del proyecto · lista · Codex

Módulo Go `github.com/eldodas/aisched`, Go 1.23+. Estructura de
`ARCHITECTURE.md` §3: `cmd/aisched`, `internal/collect`, `internal/store`,
`internal/engine`, `internal/model`. Dependencias: `spf13/cobra`,
`modernc.org/sqlite`. Nada más en el MVP.

Rutas por omisión de `ARCHITECTURE.md` §8, respetando `XDG_DATA_HOME` y
`XDG_CONFIG_HOME` y sobreescribibles por variable de entorno.

**Reloj inyectado desde el principio**: el motor y los colectores reciben una
`func() time.Time`. Ninguna llamada directa a `time.Now()` fuera de `main`.

**Aceptación**: `go build ./...` y `go vet ./...` limpios; `go test ./...` pasa;
`aisched --help` lista los comandos; binario estático (sin CGO).
**Prohibido**: credenciales o rutas absolutas del usuario en el repositorio.

### F1-2 · Modelo normalizado · depende de F1-1 · Codex

`internal/model`. Los tipos de `ARCHITECTURE.md` §5: `Window`, `ResetCredit`, `Sample`,
`TokenUsage`, con los enumerados `Provider`, `WindowKind` y `Confidence`.

**Implementar los tres invariantes** de `ARCHITECTURE.md` §5:

1. Histórico *append-only*.
2. **`Window.Started`**: una ventana con `UsedPercent == 0` y `reset_after` igual a la
   duración completa **no ha empezado**, y su `ResetsAt` no es una fecha real. Debe quedar
   imposible leer `ResetsAt` de una ventana no iniciada sin pasar por un método que lo
   señale.
3. Dato ausente ≠ cero. Las ventanas no reportadas están ausentes de la lista, no a cero.

**Aceptación**: tests de tabla para los tres invariantes; el caso real de
`RESEARCH.md` §2.1 (todo a 0 % con `reset_after_seconds` = 18000 y 604800) produce dos
ventanas con `Started == false`.

### F1-3 · Colector de la API de Codex · depende de F1-2 · Codex

`internal/collect/codex_api.go`. Dos peticiones GET con el token OAuth de
`~/.codex/auth.json`:

- `https://chatgpt.com/backend-api/wham/usage`
- `https://chatgpt.com/backend-api/wham/rate-limit-reset-credits`

Cabeceras confirmadas: `Authorization: Bearer <access_token>`,
`chatgpt-account-id: <account_id>`, `User-Agent: codex_cli_rs/<versión>`.
El plan sale del claim `chatgpt_plan_type` del `id_token`, o de `plan_type` de la
respuesta.

Esquemas reales completos en `RESEARCH.md` §2.1: usarlos como fixtures literales.

**Aceptación**: con los fixtures produce un `Sample` con las dos ventanas y los dos
reinicios, incluidos `granted_at`, `expires_at`, `status` y `title`; `source ==
"codex-api"`; `Confidence == confirmed`; timeout configurable, 30 s por omisión;
un 401 devuelve un error tipado que distingue token caducado de token inválido;
`applicable_available_count` se persiste tal cual, sin interpretarlo como "no hay
reinicios".
**Prohibido**: cualquier petición que no sea GET. No tocar la ruta de canje.
**Seguridad**: el token no aparece en logs, errores, trazas ni mensajes. Ni truncado.

### F1-4 · Colector de rollouts de Codex · depende de F1-2 · Codex

`internal/collect/codex_rollout.go`. Recorre
`~/.codex/sessions/<año>/<mes>/<día>/rollout-*.jsonl` y extrae de los `event_msg` de tipo
`token_count` el bloque `rate_limits` (`primary` 300 min, `secondary` 10080 min,
`used_percent`, `resets_at` epoch, `plan_type`, `credits`) y el bloque `info`
(`total_token_usage`, `last_token_usage`, `model_context_window`).

Es la fuente de respaldo sin red y la fuente del histórico de tokens para la Fase 5.

**Aceptación**: devuelve la muestra más reciente y, con `--since`, el histórico del rango;
ignora líneas no parseables sin abortar; `source == "codex-rollout"`; marca la antigüedad
real, que puede ser de días; no recorre el árbol completo cuando solo se pide la última
muestra. Fixture: la muestra documentada en `RESEARCH.md` §2.1.

### F1-5 · Colectores de Claude · depende de F1-2; el segundo, de D-1 · Codex

`internal/collect/claude_snapshot.go` — lee el snapshot que `claude-hud` ya escribe en
`~/.local/share/aisched/claude-usage.json`. Esquema real:
`five_hour.{used_percentage,resets_at}` y `seven_day.{...}` con **epoch en segundos**, más
`model_scoped[].{display_name,utilization,resets_at}` con `utilization` 0–100 y
**`resets_at` en ISO-8601**. Los dos formatos de fecha coexisten.

`internal/collect/claude_api.go` — `GET https://api.anthropic.com/api/oauth/usage?cedar_ember=1`
con `Authorization: Bearer`, `anthropic-beta: oauth-2025-04-20` y token con *scope*
`user:profile`. **Única vía para los reinicios extraordinarios de Claude**: bloque
`cedar_ember`, con `eligible`, `resets_left`, `resets_total`, `paused`, `starts_at`,
`ends_at`, `usable_now`. Reglas de recuento en `RESEARCH.md` §2.2.

**Aceptación**: el colector de snapshot parsea los dos formatos de fecha; `used_percentage`
ausente o nulo deja la ventana ausente, nunca a cero; respeta el umbral de frescura
(300 000 ms por omisión) y marca la muestra como obsoleta si lo supera. El colector de API
está **desactivado por omisión** y requiere opción explícita de configuración; un token sin
`user:profile` produce un error accionable que nombra el problema; `usable_now` se persiste
pero **no** se usa para contar reinicios disponibles.
**Seguridad**: el token del Keychain no se copia a disco, no se registra y no sale del
proceso salvo hacia `api.anthropic.com`.

### F1-6 · Persistencia · depende de F1-2 · Codex

`internal/store`. Esquema SQLite de `ARCHITECTURE.md` §5 con migraciones versionadas.
Histórico *append-only*.

**Aceptación**: `collect` dos veces sobre la misma lectura no duplica (clave de
idempotencia `provider` + `source` + `captured_at`); el esquema se crea solo en el primer
uso; tests de migración desde base vacía y desde la versión anterior; los reinicios se
guardan por `id`, de modo que un reinicio canjeado o caducado se detecta por cambio de
`status` y no por desaparición.

### F1-7 · Resolución de fuentes y comandos `status` y `collect` · depende de F1-3..F1-6 · Codex

`internal/collect/resolver.go` más los comandos. El resolutor aplica la prioridad por
proveedor de `ARCHITECTURE.md` §4 y, ante un fallo, **devuelve el último dato conocido con
su antigüedad visible**, nunca un silencio ni un cero.

**Aceptación**: `aisched status` muestra por proveedor el % usado de cada ventana, **si la
ventana está iniciada o no**, el próximo reinicio en hora local y UTC cuando sea real, las
ventanas por modelo si existen, el inventario de reinicios con sus caducidades, y la fuente
y antigüedad de cada dato. Con todas las fuentes caídas informa de qué falta y cómo
arreglarlo, y sale con código distinto de cero. `--format json` disponible.
`aisched collect` es idempotente y apto para cron.

### F1-8 · Tests de escenarios de consumo y reinicio · depende de F1-6 · Codex

Batería con reloj inyectado que cubra:

1. Ventana no iniciada (todo a 0 %, `reset_after` = duración completa) → no se publica
   fecha de reinicio.
2. Ventana de 5 h que se reinicia a mitad del muestreo.
3. Reinicio semanal legítimo.
4. **Reinicio semanal sospechoso**: salto a casi cero que no se publica hasta la segunda
   lectura compatible (`ARCHITECTURE.md` §7).
5. Reinicio extraordinario que caduca sin usarse.
6. Reinicio extraordinario disponible pero **no aplicable** (`applicable_available_count: 0`).
7. Dos ventanas completas en un mismo día.
8. Fuente caída con dato obsoleto.
9. Cambio de plan a mitad de semana.

**Aceptación**: un test por escenario, con aserciones sobre el estado publicado y no sobre
detalles internos. Cobertura de `internal/engine` e `internal/collect` por encima del 80 %.

### Criterios de aceptación de la Fase 1

1. `aisched status` refleja el estado real de ambos proveedores, con fuente y antigüedad.
2. `aisched collect` acumula histórico de forma idempotente, apto para cron.
3. Dos fuentes funcionando por proveedor, una de ellas local y sin red.
4. Ventanas generales y específicas de modelo diferenciadas.
5. Ventanas no iniciadas distinguidas de ventanas en curso.
6. Inventario de reinicios extraordinarios de Codex con sus caducidades; el de Claude
   cuando D-1 se resuelva, y marcado como no disponible mientras no.
7. Los tests de F1-8 pasan.
8. Ninguna credencial en el repositorio, en logs ni en mensajes de error.
9. Ninguna llamada de escritura a ningún proveedor.

---

## Fase 2 — Motor de planificación

El motor de caducidades es el componente central del proyecto y entra ya en esta fase,
porque es el que resuelve el problema real: no perder reinicios ni cuota.

### F2-1 · Ritmo de consumo · depende de F1-6 · Codex

`internal/engine/burnrate`. Tasa lineal **dentro de la ventana actual**, filtrando el
histórico por el mismo `resets_at` para que un reinicio no contamine la pendiente.
Distinguir explícitamente "pocas muestras" de "poco tiempo de señal": son problemas
distintos con soluciones distintas. Patrón de `claude-quota-planner` (MIT), reimplementado.

**Aceptación**: con menos de dos muestras en la ventana vigente no inventa un ritmo;
con menos de un minuto de señal lo señala como tal y no como falta de muestras; un
reinicio a mitad del histórico no produce una pendiente negativa ni un salto.

### F2-2 · Motor de caducidades · depende de F2-1, D-2 · Codex

`internal/engine/expiry`. Implementa `ARCHITECTURE.md` §6.4: el modelo de dos fases
`gastar → canjear → gastar`, el cálculo de `ultimo_canje_util` y `ultimo_arranque_A`, y la
detección de reinicios **no salvables**.

Comando `aisched resets`: por cada reinicio extraordinario, caducidad, si es aplicable
ahora, último momento útil para canjearlo, último momento para empezar la fase previa, y si
ya no es salvable.

**Aceptación**: el caso real de `RESEARCH.md` §8.1 (dos reinicios, caducidades 2026-12-12 y
2026-12-26, ambas ventanas sin iniciar) es un test de aceptación con el resultado esperado
escrito; un reinicio cuya fase previa ya no cabe se reporta como no salvable y **no** genera
una recomendación imposible; toda cifra derivada de los puntos por ventana sale etiquetada
como **estimada**; con la disponibilidad personal sin definir, el motor usa un valor por
omisión explícito y lo dice.

### F2-3 · Presupuesto y avisos · depende de F2-2, D-3 · Codex

Comando `aisched budget`: presupuesto semanal restante por proveedor, ritmo actual, y
capacidad que se perderá en el próximo reinicio si no se usa.

Avisos con la antelación de D-3, con mensaje accionable del tipo *"tienes un reinicio que
caduca el día 12; para aprovecharlo tienes que empezar a gastar la cuota semanal el día
7"*.

**Aceptación**: el aviso nombra la fecha de arranque, no solo la de caducidad; no se repite
más de una vez por umbral y por reinicio; con la cola de tareas vacía informa de la
capacidad que se perderá y **no propone nada**.

### F2-4 · Bucle de decisión y modos · depende de F2-2 · Codex

`internal/engine/planner`. Los cuatro pasos de `ARCHITECTURE.md` §6.5, la interfaz
`Planner` de §6.6, `GreedyPlanner` y los modos equilibrado, intensivo y adaptativo.
Valores semilla de la tabla de §6.5, todos configurables.

**Aceptación**: el planificador nunca propone un plan que exceda el presupuesto semanal
menos la reserva; los tres modos producen planes distinguibles sobre el mismo estado; una
ventana final parcial no cuenta como completa; el plan indica el arranque más tardío
posible, no solo el más temprano.

---

## Fases 3 a 7

Objetivos, entregables y criterios por fase en [`ROADMAP.md`](ROADMAP.md). **No se
detallan hasta cerrar la fase anterior**, para no planificar sobre estimaciones sin
calibrar.

Dependencia crítica de todo lo posterior: la calibración de los puntos semanales por
ventana completa. Las semillas de 16 (Codex) y 13 (Claude) vienen de los valores por
omisión de `quota-burn-for-t3`, que las declara estimaciones ajustables y no ratios del
proveedor. Mientras no haya observaciones propias, el motor planifica sobre una cifra
heredada.
