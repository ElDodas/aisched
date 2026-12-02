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

## 2. Decisión de arquitectura: ADR-001

**Aplicación independiente que usa CodexBar como dependencia de datos.**

Alternativas evaluadas en `RESEARCH.md` §6. Resumen:

- Extender `steipete/CodexBar` — descartada: Swift, macOS exclusivo, 372 MB de superficie,
  producto distinto, y la integración con el orquestador requeriría igualmente una capa
  aparte.
- Reimplementar todo desde cero — descartada como arquitectura: duplicaría la gestión de
  credenciales, Keychain, rotación de tokens y detección de reinicios dudosos que CodexBar
  ya mantiene. Conservada como **respaldo** dentro de los colectores.
- **Aplicación independiente sobre el contrato `dashboard-v1` de CodexBar** — adoptada.
  El contrato está versionado y existe para que terceros construyan encima.

**Consecuencia**: CodexBar es sustituible. Si desaparece o cambia, se reemplaza el
colector sin tocar el motor.

---

## 3. Capas

Cinco capas, con la frontera que exige el principio de separación entre obtención de
datos, persistencia, planificación, visualización y ejecución.

```
┌─────────────────────────────────────────────────────────────┐
│ cli/        aisched status · collect · budget · plan · tasks │
│ api/        (Fase 6) servidor MCP + HTTP de solo lectura     │
├─────────────────────────────────────────────────────────────┤
│ engine/     burn_rate · window_sim · planner · calibration   │
│             Planner: GreedyPlanner (MVP) | CpSatPlanner      │
├─────────────────────────────────────────────────────────────┤
│ store/      SQLite: samples · windows · resets · tasks ·     │
│             calibration · schedules                          │
├─────────────────────────────────────────────────────────────┤
│ collectors/ codexbar · claude_statusline · codex_rollout     │
│             (respaldo) native_claude · native_codex          │
└─────────────────────────────────────────────────────────────┘
```

Regla de dependencias: **hacia abajo solamente**. `engine/` no sabe de dónde vienen los
datos; `collectors/` no sabe qué se hará con ellos. El modelo normalizado de `store/` es el
único contrato compartido.

---

## 4. Colectores y prioridad de fuentes

Cada proveedor tiene varias fuentes con prioridad declarada. La muestra persistida
registra siempre cuál se usó.

| Proveedor | Prioridad 1 | Prioridad 2 | Prioridad 3 (respaldo) |
|---|---|---|---|
| Claude | snapshot de `claude-hud` — oficial, sin red | `codexbar dashboard` | `GET api.anthropic.com/api/oauth/usage` |
| Codex | `codexbar dashboard` — única vía en frío | rollout `~/.codex/sessions/**/rollout-*.jsonl` — local, sin red | `GET chatgpt.com/backend-api/wham/usage` |

Las fuentes de prioridad 3 son endpoints internos no documentados por los proveedores.
**Solo se usan si las anteriores fallan y solo con autorización explícita del usuario.**

Degradación: ante un fallo, el sistema devuelve el último dato conocido **con su
antigüedad visible**, nunca un silencio ni un cero.

---

## 5. Modelo de datos

Esquema normalizado, independiente del proveedor. Toda muestra lleva procedencia y
confianza.

```python
class Window(BaseModel):
    kind: Literal["session", "weekly", "weekly_scoped"]
    scope: str | None          # "all" | "sonnet" | "opus" | "fable" | ...
    used_percent: float        # 0..100
    resets_at: datetime        # UTC
    window_minutes: int        # 300 | 10080

class ResetCredit(BaseModel):
    available: int
    next_expires_at: datetime | None
    redeemable_now: bool | None   # Claude: usable_now; puede ser desconocido

class Sample(BaseModel):
    provider: Literal["codex", "claude"]
    captured_at: datetime
    source: str                # "claude-hud" | "codexbar" | "codex-rollout" | ...
    confidence: Literal["confirmed", "estimated", "unknown"]
    plan: str | None
    windows: list[Window]
    reset_credits: ResetCredit | None
    tokens: TokenUsage | None
```

Tablas SQLite: `samples`, `windows`, `reset_credits`, `tasks`, `task_observations`,
`calibration`, `schedules`, `availability`.

Invariante: **una muestra nunca se sobreescribe.** El histórico es *append-only*; las
correcciones se modelan como muestras posteriores.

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

### 6.4 Interfaz del planificador

```python
class Planner(Protocol):
    def plan(self, state: SystemState, horizon: Horizon, mode: Mode) -> Schedule: ...

Mode = Literal["balanced", "intensive", "adaptive"]
```

`GreedyPlanner` en el MVP: voraz por valor/coste más búsqueda local. `CpSatPlanner` con
OR-Tools se añade sin tocar nada más cuando entren las restricciones de la Fase 4.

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

1. **Naturales** — `resets_at` de cada ventana. Dato directo del proveedor.
2. **Extraordinarios** — inventario canjeable con caducidad.
   Codex: `wham/rate-limit-reset-credits`.
   Claude: bloque `cedar_ember` de la respuesta de uso (*Limit Reset Credits*,
   "Reset for free"), con `eligible`, `resets_left`, `paused`, `starts_at`, `ends_at`,
   `usable_now`.
   **El sistema los detecta y recomienda cuándo usarlos. Nunca los canjea.**
3. **Caducidades** — un reinicio extraordinario que caduca sin usarse es capacidad
   perdida, y el planificador debe avisar antes.

**Reinicios dudosos**: un salto de la ventana semanal a casi cero no se publica hasta
tener dos lecturas compatibles. CodexBar documenta esta salvaguarda porque la fuente
miente ocasionalmente; se replica.

---

## 8. Stack técnico

| Elemento | Elección | Motivo |
|---|---|---|
| Lenguaje | Python 3.12, gestionado con `uv` | Lenguaje de los dos precedentes algorítmicos; camino más corto a MCP en la Fase 6; encaja con scripts de Obsidian |
| Persistencia | SQLite, un fichero | Sin servidor, consultable desde fuera, suficiente para unos miles de registros al mes |
| Modelo | Pydantic | `source`, `captured_at` y `confidence` obligatorios en toda muestra |
| CLI | Typer | — |
| Tests | pytest con relojes congelados y fixtures reales | Escenarios de consumo y reinicio, según los principios de desarrollo |
| GUI | ninguna en el MVP | Motor funcional antes que interfaz |
| OR-Tools | no en el MVP | ADR-002 |

---

## 9. Límites del sistema

Lo que este proyecto **no** hace, por diseño:

- No lanza, modifica ni supervisa agentes.
- No canjea reinicios extraordinarios ni activa gasto adicional.
- No consume cuota para llenar huecos: si la cola de tareas está vacía, informa de la
  capacidad que se perderá y no propone nada.
- No sustituye ni modifica el orquestador actual del usuario.
- No escribe nada en los proveedores. Todas las llamadas son de solo lectura.
