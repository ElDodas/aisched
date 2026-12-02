# ARCHITECTURE.md

Arquitectura y decisiones técnicas del planificador de sesiones de IA.

> **Estado: PROPUESTA.** Todo lo que sigue deriva de la Fase 0 y está pendiente de
> aprobación. Nada se implementa hasta que la decisión esté confirmada.
> Las conclusiones que la sustentan están en [`RESEARCH.md`](RESEARCH.md).

---

## 1. Principio rector

Una capa **independiente de gestión de recursos**, no un orquestador. El sistema lee
cuotas, almacena histórico, planifica y recomienda. **No ejecuta agentes, no canjea
reinicios y no activa gasto.** La orquestación sigue siendo del usuario y de su sistema
actual; este proyecto se integra después como fuente de datos y de recomendaciones.

---

## 2. Decisiones de arquitectura

Un ADR (*Architecture Decision Record*) es simplemente una decisión técnica escrita con su
motivo, para no volver a discutirla sin un motivo nuevo. Estas son las que hay.

### ADR-001 — Aplicación independiente con clientes nativos

**Decisión**: aplicación propia que habla directamente con los endpoints de cada proveedor,
sin intermediarios. CodexBar **no se instala**; queda como referencia de implementación.

Alternativas evaluadas en `RESEARCH.md` §6:

- *Extender `steipete/CodexBar`* — descartada: Swift, macOS exclusivo, 372 MB, producto
  distinto, y la integración con el orquestador requeriría igualmente una capa aparte.
- *Usarlo como dependencia de datos vía su contrato `dashboard-v1`* — descartada tras la
  verificación en vivo. Ese contrato está orientado a presentación y aplana justo lo que
  necesitamos: de los reinicios extraordinarios expone un resumen (`N disponibles`, próxima
  caducidad), mientras la llamada directa devuelve `granted_at`, `expires_at`, `status`,
  `redeem_started_at`, `redeemed_at` y `applicable_available_count`, que es lo que alimenta
  el motor de caducidades.
- *Clientes nativos propios* — **adoptada**. Verificados en vivo y funcionando el
  2026-12-02. Obtienen estrictamente más datos, sin dependencias, en un binario que puede
  ir a cron.

**Riesgo**: los endpoints son internos y no documentados.
**Mitigación**: dos fuentes locales de respaldo que no dependen de ningún endpoint — el
rollout jsonl de Codex y el snapshot del *statusline* de Claude, este último un mecanismo
oficial y soportado.

### ADR-003 — Go como lenguaje

**Decisión**: Go 1.23+.

Preferencia del usuario, y encaja con la forma del proyecto: un binario estático sin
dependencias de ejecución, apto para cron y para un *daemon* ligero, con cliente HTTP y
JSON en la biblioteca estándar. El argumento que había a favor de Python —ser el lenguaje
de los precedentes algorítmicos— se cae al mirar qué se reutiliza de verdad: unas 30 líneas
de aritmética de `claude-quota-planner`, y de `quota-burn-for-t3` (JavaScript) solo un bucle
de decisión descrito en prosa. Para el servidor MCP de la Fase 6 existe `mark3labs/mcp-go`.

---

## 3. Capas

Cinco capas, con la frontera que exige el principio de separación entre obtención de
datos, persistencia, planificación, visualización y ejecución.

```
┌─────────────────────────────────────────────────────────────┐
│ cmd/aisched         status · collect · budget · resets ·     │
│                     plan · tasks                             │
│ (Fase 6)            servidor MCP + HTTP de solo lectura      │
├─────────────────────────────────────────────────────────────┤
│ internal/engine     burnrate · windowsim · expiry ·          │
│                     planner · calibration                    │
│                     Planner: Greedy (MVP) | CpSat (Fase 4)   │
├─────────────────────────────────────────────────────────────┤
│ internal/store      SQLite: samples · windows · resets ·     │
│                     tasks · calibration · schedules          │
├─────────────────────────────────────────────────────────────┤
│ internal/collect    codex_api · codex_rollout ·              │
│                     claude_snapshot · claude_api             │
└─────────────────────────────────────────────────────────────┘
```

Regla de dependencias: **hacia abajo solamente**. `engine` no sabe de dónde vienen los
datos; `collect` no sabe qué se hará con ellos. El modelo normalizado de `store` es el
único contrato compartido.

---

## 4. Colectores y prioridad de fuentes

Cada proveedor tiene varias fuentes con prioridad declarada. La muestra persistida
registra siempre cuál se usó.

| Proveedor | Prioridad 1 | Prioridad 2 | Prioridad 3 |
|---|---|---|---|
| Codex | `wham/usage` + `wham/rate-limit-reset-credits` — verificados en vivo, inventario completo de reinicios | rollout `~/.codex/sessions/**/rollout-*.jsonl` — local, sin red | — |
| Claude | snapshot de `claude-hud` — oficial, sin red, ya activado | `oauth/usage?cedar_ember=1` — **única vía para los reinicios extraordinarios** | CLI PTY (`claude /status`) |

Credenciales: Codex lee el token OAuth de `~/.codex/auth.json`; Claude lo lee del Keychain
(`Claude Code-credentials`). Cabeceras de Codex confirmadas: `Authorization: Bearer`,
`chatgpt-account-id`, `User-Agent: codex_cli_rs/<versión>`. Claude requiere además
`anthropic-beta: oauth-2025-04-20` y un token con *scope* `user:profile`.

Los endpoints de prioridad 1 de Codex y 2 de Claude son internos y no documentados por los
proveedores. Están verificados pero pueden cambiar sin aviso.

Degradación: ante un fallo, el sistema devuelve el último dato conocido **con su
antigüedad visible**, nunca un silencio ni un cero.

---

## 5. Modelo de datos

Esquema normalizado, independiente del proveedor. Toda muestra lleva procedencia y
confianza.

```go
type Window struct {
    Kind        WindowKind // session | weekly | weeklyScoped
    Scope       string     // "all" | "sonnet" | "opus" | "fable" | ...
    UsedPercent float64    // 0..100
    Duration    time.Duration
    ResetsAt    time.Time  // válido solo si Started
    Started     bool       // ver invariante 2
}

type ResetCredit struct {
    ID             string
    Provider       Provider
    Title          string    // "Full reset (Weekly + 5 hr)"
    Scope          []WindowKind // qué ventanas reinicia
    Status         string    // available | redeeming | redeemed | expired
    GrantedAt      time.Time
    ExpiresAt      time.Time
    ApplicableNow  *bool     // nil = desconocido
    SupportedByPlan bool
}

type Sample struct {
    Provider     Provider   // codex | claude
    CapturedAt   time.Time
    Source       string     // "codex-api" | "codex-rollout" | "claude-hud" | "claude-api"
    Confidence   Confidence // confirmed | estimated | unknown
    Plan         string
    Windows      []Window
    ResetCredits []ResetCredit
    Tokens       *TokenUsage
}
```

Tablas SQLite: `samples`, `windows`, `reset_credits`, `tasks`, `task_observations`,
`calibration`, `schedules`, `availability`.

**Invariante 1 — el histórico es *append-only*.** Una muestra nunca se sobreescribe; las
correcciones se modelan como muestras posteriores.

**Invariante 2 — una ventana con `UsedPercent == 0` y `reset_after == duración completa`
no ha empezado, y su `ResetsAt` no es una fecha real.** Confirmado en vivo: con todo a cero,
Codex devuelve `reset_after_seconds` igual a la duración íntegra de la ventana, es decir
"ahora + duración". Persistir eso como fecha de reinicio produciría un calendario
inventado. El reloj de la ventana arranca con la primera petición, no con el calendario.

**Invariante 3 — un dato ausente no es un cero.** Si el proveedor no reporta una ventana,
la ventana está ausente.

---

## 6. Motor de planificación

### 6.1 Ritmo de consumo

Tasa lineal calculada **dentro de la ventana actual**, filtrando el histórico por el mismo
`resets_at` para que un reinicio no contamine la pendiente. Se distingue explícitamente
"pocas muestras" de "poco tiempo de señal": son problemas distintos y la salida lo indica.
Patrón tomado de `claude-quota-planner` (MIT).

### 6.2 Dos magnitudes por ventana

La distinción central de la Fase 2:

- `capacidad` — % de presupuesto semanal que consume saturar la ventana.
- `tiempo_efectivo` — minutos de trabajo humano necesarios para consumirla.

**Duración de la ventana ≠ tiempo para agotarla.** Una ventana dura 5 h de reloj;
saturarla puede costar 90 min de trabajo intenso o no lograrse en 5 h de trabajo ligero.
`tiempo_efectivo` se calibra por observación, nunca se asume.

### 6.3 La restricción que manda es la semanal

Una semana tiene 33,6 ventanas de 5 h. Si una ventana completa de Codex cuesta ~16 % del
presupuesto semanal (hipótesis **ESTIMADA**, pendiente de calibrar), el presupuesto solo
da para ~6,25 ventanas completas. El planificador no decide "cuándo abrir una ventana de
5 h" sino **cómo repartir ~6 ventanas saturadas a lo largo de la semana**.

Métrica de éxito: **no** "% de cuota consumida", sino "% de cuota consumida en trabajo que
se quería hacer de todas formas".

### 6.4 Motor de caducidades — `internal/engine/expiry`

Es el componente central del proyecto y no existe en ninguna herramienta revisada.
Razonamiento completo en `RESEARCH.md` §8.1.

**Un reinicio extraordinario no se canjea, se consume en dos fases:**

```
gastar la cuota  →  canjear el reinicio  →  gastar la cuota fresca
     fase A              instante                   fase B
```

La fase A es obligatoria porque un reinicio no es aplicable sobre una cuota vacía
(confirmado: `applicable_available_count: 0` con ambas ventanas al 0 %). La fase B es
obligatoria porque sin ella se canjea un reinicio para no usarlo. **Las dos tienen que
caber antes de la caducidad.** Un reinicio se pierde por no haber empezado la fase A a
tiempo, no por olvidar el canje.

**La restricción dura es el tiempo de reloj, no la cuota.** Las ventanas de 5 horas son
secuenciales: una no empieza hasta que la anterior se reinicia. Agotar un presupuesto
semanal son ~6 ventanas, o sea **30 horas de reloj como mínimo**, y en la práctica más
porque hay que estar delante. Cuatro ventanas en un día son veinte horas y eso no ocurre.

**La caducidad útil no es la declarada.** Después de un reinicio natural la cuota vuelve a
100 % por sí sola, así que un reinicio extraordimado canjeado más tarde no aporta nada: su
valor se desploma a cero en el reinicio natural, no en la fecha del proveedor.

```
caducidad_util = min(caducidad_declarada, proximo_reinicio_natural)
```

Con los datos reales eso le quita 3 días de vida útil al reinicio de Codex y 19 horas al de
Claude (`RESEARCH.md` §8.2).

Cálculo completo que expone el motor:

```
ventanas_necesarias     = presupuesto_restante / puntos_por_ventana
horas_de_reloj_minimas  = ventanas_necesarias × duración_ventana
dias_necesarios         = ventanas_necesarias / ventanas_por_dia(disponibilidad)

caducidad_util      = min(caducidad_declarada, proximo_reinicio_natural)
ultimo_canje_util   = caducidad_util − tiempo_fase_B
ultimo_arranque_A   = ultimo_canje_util − tiempo_fase_A − margen
```

`ventanas_por_dia` viene de la disponibilidad personal del usuario, no de dividir 24 entre
5. Valor actual: **2**. Si `ultimo_arranque_A` ya pasó, el reinicio **no es salvable** y el
motor lo dice en lugar de proponer un plan imposible.

**Momento de canje óptimo**: en cuanto la utilización sea máxima, y nunca después de
`caducidad_util`. Llegar al 100 % tres días antes del límite y esperar no aporta nada;
canjear ya adelanta el ciclo siguiente, y más ciclos al mes es más capacidad.

**Diferencia por proveedor en el requisito de gasto previo.** Codex exige haber consumido
(`applicable_available_count: 0` con las ventanas a cero). Claude no
(`use_requires_limit: false`), pero la aritmética lo exige igual: canjear al 31 % devuelve
100 % y gana 31 puntos netos; canjear al 100 % gana 100. **Obligatorio en Codex por
técnica, en Claude por aritmética.**

**Avisa, no automatiza.** Antelación configurable (tres días por omisión) con un mensaje
accionable: *"tienes un reinicio que caduca el día 12; para aprovecharlo tienes que empezar
a gastar la cuota semanal el día 7"*. El canje lo hace el usuario.

### 6.5 Bucle de decisión

Adaptado de `quota-burn-for-t3` (MIT), pasos 2 a 5 de su bucle automático:

1. Restar la reserva semanal al presupuesto semanal restante.
2. Proyectar capacidad desde la ventana actual hasta la fecha límite relevante —reinicio
   semanal natural, o la caducidad de un reinicio extraordinario—, truncando cada ventana
   proyectada en ese límite.
3. Limitar cada ventana proyectada por su reserva **y por el tiempo disponible**.
   Convertir tiempo en puntos con `puntos_por_ventana / minutos_para_llenar_una_ventana`:
   una ventana final de 15 minutos no cuenta como completa.
4. **Encontrar el arranque más tardío que aún deja capacidad suficiente** para gastar el
   presupuesto, menos el margen de antelación. Si la capacidad ya es insuficiente,
   proponer arrancar cuanto antes y decir cuánto se va a perder.

Valores semilla, todos **estimados** y calibrables (origen: valores por omisión de
`quota-burn-for-t3`):

| Parámetro | Semilla |
|---|---|
| Puntos semanales por ventana completa de Codex | 16 |
| Puntos semanales por ventana completa de Claude | 13 |
| Tiempo para llenar una ventana completa | 60 min |
| **Ventanas de 5 h por día (disponibilidad del usuario)** | **2** |
| Reserva de cuota semanal | 10 % |
| Reserva de cuota de sesión | 5 % |
| Antelación sobre la fecha límite | 60 min |
| Recordatorios fijos de caducidad | 8 días · 4 días · 24 h |

El aviso principal **no es un valor fijo**: se dispara en `ultimo_arranque_A`, calculado.
Los recordatorios fijos son solo red de seguridad. Razón en `RESEARCH.md` §8.4: con 2
ventanas al día, encadenar las dos fases de gasto necesita 6,2 días en Codex y 7,7 en
Claude, así que un aviso a tres días llega cuando ya no hay plan posible.

**Modo Observación como estado inicial**: el sistema calcula y recomienda sin que nada
dependa de él. Es además el único modo que existe, porque este proyecto no ejecuta.

### 6.6 Interfaz del planificador

```go
type Planner interface {
    Plan(state SystemState, horizon Horizon, mode Mode) (Schedule, error)
}

// Mode: ModeBalanced | ModeIntensive | ModeAdaptive
```

`GreedyPlanner` en el MVP: voraz por valor/coste más búsqueda local. Un `CpSatPlanner` se
añade sin tocar nada más cuando entren las restricciones de la Fase 4. En Go, CP-SAT se
usaría vía el binario de OR-Tools o un servicio aparte, lo que refuerza mantener la
decisión detrás de esta interfaz.

### ADR-002 — Heurística antes que OR-Tools

El espacio de decisión del MVP es elegir ~6 franjas entre ~34, con dos proveedores. Un
voraz lo resuelve en milisegundos, y el error de las **estimaciones de consumo** es
órdenes de magnitud mayor que el error del **optimizador**: un solver ahora optimizaría con
precisión datos inventados.

OR-Tools se reevalúa en la Fase 4, cuando haya dependencias entre tareas, cadenas
obligadas Claude→Codex→Claude, reserva de capacidad para revisiones y varios proyectos con
prioridades. Eso sí es *scheduling* con precedencias y recursos acumulables, terreno
natural de CP-SAT.

---

## 7. Reinicios

Tres clases, modeladas por separado:

1. **Naturales** — `resets_at` de cada ventana, **solo si la ventana está iniciada**
   (invariante 2). Dato directo del proveedor.
2. **Extraordinarios** — inventario canjeable con caducidad.
   Codex: `wham/rate-limit-reset-credits`, confirmado. Reinicia **las dos ventanas a la
   vez** ("Full reset (Weekly + 5 hr)") y caduca a los **30 días exactos de la concesión**.
   Claude: bloque `cedar_ember` de la respuesta de uso (*Limit Reset Credits*,
   "Reset for free"), con `eligible`, `resets_left`, `paused`, `starts_at`, `ends_at`,
   `usable_now`. Pendiente de verificación en vivo.
   **El sistema los detecta y recomienda cuándo usarlos. Nunca los canjea.**
3. **Caducidades** — gestionadas por el motor de §6.4. Un reinicio que caduca sin usarse
   es capacidad perdida, y el aviso debe llegar con tiempo para las dos fases de gasto.

**Reinicios dudosos**: un salto de la ventana semanal a casi cero no se publica hasta
tener dos lecturas compatibles. CodexBar documenta esta salvaguarda porque la fuente
miente ocasionalmente; se replica.

---

## 8. Stack técnico

| Elemento | Elección | Motivo |
|---|---|---|
| Lenguaje | Go 1.23+ | ADR-003: binario estático, cron y *daemon* sin dependencias de ejecución |
| Persistencia | SQLite vía `modernc.org/sqlite` (sin CGO) | Un fichero, sin servidor, consultable desde fuera, suficiente para unos miles de registros al mes; sin CGO el binario sigue siendo estático |
| HTTP y JSON | biblioteca estándar | Los dos endpoints no necesitan nada más |
| CLI | `spf13/cobra` | — |
| Tests | `testing` con reloj inyectado y fixtures reales | Escenarios de consumo y reinicio; nada de `time.Now()` directo en el motor |
| MCP (Fase 6) | `mark3labs/mcp-go` | — |
| GUI | ninguna en el MVP | Motor funcional antes que interfaz |
| OR-Tools | no en el MVP | ADR-002 |

Rutas por omisión, respetando XDG:

| Qué | Dónde |
|---|---|
| Base de datos | `~/.local/share/aisched/aisched.db` |
| Snapshot de Claude escrito por `claude-hud` | `~/.local/share/aisched/claude-usage.json` (ya activado) |
| Configuración | `~/.config/aisched/config.toml` |

---

## 9. Límites del sistema

Lo que este proyecto **no** hace, por diseño:

- No lanza, modifica ni supervisa agentes.
- No canjea reinicios extraordinarios ni activa gasto adicional.
- No consume cuota para llenar huecos: si la cola de tareas está vacía, informa de la
  capacidad que se perderá y no propone nada.
- No sustituye ni modifica el orquestador actual del usuario.
- No escribe nada en los proveedores. Todas las llamadas son de solo lectura.
