# RESEARCH.md — Fase 0

Investigación y análisis de soluciones existentes para un sistema de planificación
dinámica del consumo de suscripciones de Codex y Claude Code.

- **Fecha**: 2026-12-02
- **Estado**: Fase 0 completada, pendiente de revisión y decisión de arquitectura
- **Autor**: Claude (investigación), con verificación sobre el sistema local

---

## 0. Nota previa sobre el documento de partida

El archivo `AI-Usage-Scheduler-PLAN.md` **no existe** en el repositorio ni en
`~/Downloads`, `~/Desktop`, `~/Documents` ni en el resto de `~/Dev`. La investigación se ha
realizado a partir del roadmap aportado en la conversación.

Consecuencia: dos de los repositorios referenciados no se han podido identificar con
certeza porque solo se conoce su nombre abreviado:

| Nombre en el plan | Estado | Candidato más probable |
|---|---|---|
| CodexBar | **Identificado** | `steipete/CodexBar` |
| Quota Burn for T3 | **No confirmado** | `ceptln/quota-burner` (no hay ningún repositorio público que combine "quota burn" y "T3") |
| CQ | **No confirmado** | Ningún `cq` público trata de cuotas de IA. Candidatos descartados: `mozilla-ai/cq`, `baldimario/cq`, `markus-wa/cq`, `nccgroup/cq`. Posibles sustitutos funcionales: `grzegorz-raczek-unit8/claude-quota`, `babs/claude-quota`, `InertiaUK/claude-quota-proxy` |

Para cerrar este punto hace falta el documento original o las URL exactas.

---

## 1. Niveles de confianza de la información

Todo el documento etiqueta los hallazgos en tres niveles, según el principio de
"distinguir información confirmada, estimada y desconocida":

- **CONFIRMADO**: verificado ejecutando o leyendo datos reales en este equipo.
- **DOCUMENTADO**: descrito en el código o la documentación de un proyecto de
  terceros fiable, pero no ejecutado aquí.
- **DESCONOCIDO / ESTIMADO**: hipótesis pendiente de calibración.

---

## 2. Mecanismos reales de obtención de cuotas

### 2.1 Codex (ChatGPT Plus)

**CONFIRMADO.** El plan activo de la cuenta es `plus`, leído del claim
`https://api.openai.com/auth/chatgpt_plan_type` del `id_token` de
`~/.codex/auth.json`.

**CONFIRMADO.** Codex CLI escribe los límites de uso reales en cada rollout de sesión,
en `~/.codex/sessions/<año>/<mes>/<día>/rollout-*.jsonl`, dentro de los eventos
`event_msg` de tipo `token_count`. Muestra real capturada el 2026-11-25:

```json
"rate_limits": {
  "limit_id": "codex",
  "limit_name": null,
  "primary":   { "used_percent": 5.0,  "window_minutes": 300,   "resets_at": 1795661070 },
  "secondary": { "used_percent": 35.0, "window_minutes": 10080, "resets_at": 1795745648 },
  "credits":   { "has_credits": false, "unlimited": false, "balance": "0" },
  "individual_limit": null,
  "spend_control_reached": null,
  "plan_type": "plus",
  "rate_limit_reached_type": null
}
```

Interpretación:

- `primary` = ventana de 5 horas (`window_minutes: 300`).
- `secondary` = ventana semanal (`window_minutes: 10080` = 7 días).
- `resets_at` es epoch en segundos, UTC.
- El mismo evento trae `total_token_usage`, `last_token_usage` y `model_context_window`,
  lo que permite correlacionar porcentaje de cuota con tokens consumidos — base directa
  para la Fase 5.

Esta es la fuente **local, gratuita y sin red** más fiable para Codex. Su limitación es
que solo se actualiza cuando hay una sesión activa: no sirve para conocer la cuota en frío.

**CONFIRMADO.** `codex-cli 0.172.0` **no tiene** ningún subcomando `usage`, `limits` o
`quota`. Los subcomandos existentes son `agents, exec, review, login, logout, mcp, plugin,
app-server, remote-control, app, completion, update, doctor, sandbox, debug, apply, resume,
queue, archive, delete, migrate-rollouts, migrate-nfs-db, unarchive, fork, cloud,
exec-server, features`. No hay vía oficial de consulta en frío por CLI.

**DOCUMENTADO.** CodexBar obtiene la cuota en frío contra dos endpoints no documentados
por OpenAI, usando el token OAuth de `~/.codex/auth.json`:

- `GET https://chatgpt.com/backend-api/wham/usage` — ventanas `rate_limit.primary_window`
  y `rate_limit.secondary_window`. Configurable vía `chatgpt_base_url` en
  `~/.codex/config.toml`.
- `GET https://chatgpt.com/backend-api/wham/rate-limit-reset-credits` — **inventario de
  reinicios extraordinarios**, con sus caducidades. CodexBar lo consulta una vez por
  refresco y expone cada caducidad disponible. **CodexBar no canjea ni modifica estos
  créditos.**

**PENDIENTE DE AUTORIZACIÓN.** La verificación en vivo de estos endpoints con el token
local fue bloqueada por el clasificador de permisos de esta sesión. Queda como primera
tarea de validación de la Fase 1, bien autorizando la llamada, bien instalando el CLI de
CodexBar y usando `codexbar usage --format json`.

**DOCUMENTADO.** Codex también expone un RPC local vía `codex app-server`
(daemon en `~/.codex/app-server-daemon`), que CodexBar usa como vía alternativa.

### 2.2 Claude Code (plan de suscripción)

**CONFIRMADO.** Claude Code entrega los límites de uso **por un mecanismo oficial y
soportado**: el JSON que envía por *stdin* al comando de *statusline*. Esquema verificado
en el código y los tests de `claude-hud 0.8.0`, instalado en este equipo
(`~/.claude/plugins/cache/claude-hud/claude-hud/0.8.0/src/types.ts`):

```jsonc
"rate_limits": {
  "five_hour":  { "used_percentage": 33, "resets_at": 1784115000 },   // epoch segundos
  "seven_day":  { "used_percentage": 21, "resets_at": 1784613600 },
  "model_scoped": [                                                   // campo aditivo
    { "display_name": "Fable", "utilization": 38, "resets_at": "2026-07-21T06:00:00.000Z" }
  ]
}
```

Diferencias de esquema relevantes: las ventanas generales usan `used_percentage` + epoch;
las ventanas **específicas de modelo** usan `utilization` (0–100) + ISO-8601. El campo
`model_scoped` solo aparece cuando el servidor devuelve ventanas por modelo. Esto cubre
directamente el requisito de "diferenciar los límites generales de los específicos de
cada modelo".

**CONFIRMADO.** `claude-hud` es el *statusline* activo de este equipo
(`~/.claude/settings.json`) y sabe **escribir un snapshot JSON a disco** mediante
`display.externalUsageWritePath`, con un *throttle* de 30 s
(`EXTERNAL_USAGE_WRITE_THROTTLE_MS`) y un umbral de frescura configurable
(`externalUsageFreshnessMs`, por omisión 300 000 ms). Hoy esa opción está sin configurar.

Consecuencia práctica de primer orden: **se puede obtener un histórico de cuota de Claude
sin ningún proceso nuevo, sin red y sin credenciales**, activando una opción de un plugin
ya instalado. Es la vía preferente según el principio de "mecanismos oficiales".

**CONFIRMADO.** Claude Code no guarda en local ningún fichero con porcentajes de cuota.
Lo único persistido es coste y tokens: `~/.claude/metrics/costs.jsonl` (una línea por
*snapshot*, con `model`, `input_tokens`, `output_tokens`, `cache_write_tokens`,
`cache_read_tokens`, `estimated_cost_usd`, `session_id`, `transcript_path`) y
`~/.claude/metrics/cost-snapshots/`. Útil para la Fase 5, insuficiente para la Fase 1.

**DOCUMENTADO.** CodexBar usa tres rutas alternativas para Claude, con orden de
selección distinto en app y en CLI:

1. **OAuth API**: `GET https://api.anthropic.com/api/oauth/usage?cedar_ember=1`
   con `Authorization: Bearer <access_token>` y `anthropic-beta: oauth-2025-04-20`.
   Requiere *scope* `user:profile`; los tokens de `claude setup-token`
   (solo `user:inference`) **no sirven**. Ventanas devueltas:
   `five_hour`, `seven_day` (con `seven_day_oauth_apps` como respaldo),
   `seven_day_sonnet`, `seven_day_opus`, `limits[].weekly_scoped`,
   `seven_day_routines` / `seven_day_cowork` y `extra_usage`.
2. **Web API (cookies de `claude.ai`)**:
   `GET https://claude.ai/api/organizations` → UUID de organización, y
   `GET https://claude.ai/api/organizations/{orgId}/usage?cedar_ember=1`.
   Añade `overage_spend_limit` y `prepaid/credits`.
3. **CLI PTY**: automatización de `claude /status`. No reporta créditos de reinicio.

**DOCUMENTADO — reinicios extraordinarios de Claude.** Son los *Limit Reset Credits*
("Reset for free" en Claude → Settings → Usage). Llegan en el bloque `cedar_ember` de la
misma respuesta de uso. Semántica según CodexBar:

- Requieren `eligible: true`.
- El recuento suma `resets_left` sobre las concesiones que, en el momento del refresco,
  no están pausadas (`paused`), ya han empezado (`starts_at`) y no han caducado (`ends_at`).
- `usable_now` **no** se consulta: un reinicio guardado sigue contando aunque Claude
  bloquee su uso en ese instante.
- Son datos **solo en vivo**: no se restauran de caché ni de snapshots sincronizados.
- **CodexBar nunca canjea un reinicio.** Hay que hacerlo en claude.ai o Claude Desktop.

Esto encaja con el principio de "no canjear automáticamente reinicios sin autorización":
lo correcto es *detectar y recomendar*, nunca ejecutar.

### 2.3 Resumen de fuentes por proveedor

| Dato | Codex | Claude Code |
|---|---|---|
| Ventana 5 h | rollout jsonl (local) / `wham/usage` | *statusline* stdin (oficial) / `oauth/usage` |
| Ventana semanal | rollout jsonl (local) / `wham/usage` | *statusline* stdin / `oauth/usage` |
| Límites por modelo | No observado | `model_scoped` / `seven_day_sonnet`, `seven_day_opus`, `limits[].weekly_scoped` |
| Reinicios extraordinarios | `wham/rate-limit-reset-credits` | `cedar_ember` en `oauth/usage` |
| Consumo en frío sin red | No | No |
| Histórico de tokens/coste | rollout jsonl | `~/.claude/metrics/costs.jsonl` + transcripts |

---

## 3. Limitaciones técnicas de cada proveedor

1. **No hay API oficial de cuotas en ninguno de los dos.** Todo consumo en frío depende
   de endpoints internos (`chatgpt.com/backend-api/wham/*`,
   `api.anthropic.com/api/oauth/usage`) que pueden cambiar sin aviso. Es el riesgo
   principal del proyecto y obliga a una capa de adaptadores con respaldo.
2. **Granularidad de porcentaje entera.** Ambos proveedores reportan porcentajes
   redondeados (los parsers de terceros los *clampan* a 0–100 y los redondean). Una tarea
   pequeña puede no mover el indicador: el motor no puede asumir resolución fina.
3. **Solo hay señal cuando hay sesión.** Las vías locales (rollout de Codex, *statusline*
   de Claude) únicamente emiten durante una sesión activa. En frío hay que consultar la
   red o aceptar datos envejecidos, con marca de antigüedad explícita.
4. **Claude solo expone un porcentaje, nunca una capacidad absoluta.** No se sabe cuántos
   tokens equivale un 1 %, y la equivalencia varía por modelo, nivel de razonamiento y uso
   de caché. Obliga a calibración empírica (Fase 5).
5. **Reinicios extraordinarios no son deterministas.** `usable_now` lo controla el
   servidor; `paused` y `starts_at` pueden retener una concesión. Hay que modelarlos como
   inventario con caducidad, no como recurso disponible garantizado.
6. **La ventana semanal no es un calendario.** Es una ventana deslizante de 10 080
   minutos con su propio `resets_at`. CodexBar documenta además que vigila reinicios
   semanales "sospechosos" (un salto a casi cero exige doble confirmación) porque la
   fuente miente ocasionalmente. Nuestro motor debe aplicar la misma prudencia antes de
   dar por buena una liberación de capacidad.
7. **El scope del token importa.** En Claude, `user:inference` no basta; se requiere
   `user:profile`. En Codex, los adaptadores externos aceptan solo tokens OAuth, no
   claves de API.
8. **Codex Plus en este equipo no tiene créditos**: `credits.has_credits: false`,
   `balance: "0"`. Si hay inventario de reinicios extraordinarios, es un recurso distinto
   de los créditos de gasto.

---

## 4. Análisis de los proyectos existentes

### 4.1 `steipete/CodexBar` — referencia principal

| Campo | Valor |
|---|---|
| Licencia | **MIT** |
| Estrellas | ~23 500 |
| Lenguaje | Swift 6.2+ |
| Tamaño | ~372 MB |
| Último push | activo (diciembre 2026) |
| Plataformas | macOS (app + CLI), Linux (CLI + Homebrew + tarballs) |

Es, con diferencia, la solución más madura. Lo decisivo no es la app de barra de menús,
sino que **publica un CLI independiente y un contrato JSON versionado**:

- `codexbar usage --format json --pretty` — uso de los proveedores habilitados.
  El JSON incluye `resetCredits` con `available` y `nextExpiresAt`, `rateWindowLabels`
  y un array genérico `usage.details`.
- `codexbar dashboard` — un único documento JSON del **contrato `dashboard-v1`** y salida.
  No arranca servidor, no necesita token, exit 0 incluso con errores parciales por
  proveedor, `--timeout 0..86400`.
- `codexbar serve` — servidor HTTP en primer plano: `/usage`, `/cost`,
  `/dashboard/v1/snapshot` (con *bearer token*, y *fail closed*: sin token configurado
  todo responde 401), más una web UI en `/`. En *bind* no-loopback el token protege
  **todas** las rutas de datos.
- `codexbar guard --provider <id> --min-remaining <n> --window <session|weekly> --json`
  — **puerta de automatización por cuota restante**, con códigos de salida estables:
  `0` seguro, `1` por debajo del umbral, `64` argumentos inválidos,
  `69` cuota no comprobable o ventana no disponible. `--fail-open` convierte 69 en 0.
- `codexbar hooks watch` — sondea proveedores y dispara *hooks* en transiciones reales de
  cuota y estado, incluido `usage_updated`. Sin este comando los *hooks* solo se disparan
  desde la app de macOS, así que una instalación *headless* es viable.
- `codexbar cost` — coste por tokens de Claude, Codex, Cursor, Antigravity y otros.
- Configuración en `~/.config/codexbar/config.json` (XDG) o `CODEXBAR_CONFIG`.

Componentes internos que resuelven problemas que también tenemos:
`HistoricalUsagePace.swift`, `QuotaBurndownChartMenuView.swift`,
`AutomaticQuotaSelection.swift`, `LimitResetNotifications.swift` y un diseño documentado
de avisos predictivos de ritmo
(`docs/superpowers/specs/2026-07-01-predictive-pace-warning-notifications-design.md`).

**Conclusión**: usarlo como **dependencia de datos**, no como base a extender. Es un
proyecto Swift grande, con su propia disciplina de *release*, pruebas y producto de barra
de menús; meter dentro un planificador y un calendario sería ir contra su grano. Su
contrato `dashboard-v1` existe precisamente para que terceros construyan encima.

**Riesgo asumido**: un fallo o cambio de los endpoints internos nos deja sin datos en
frío. Mitigación en la sección 7.

### 4.2 `FlukRocker/claude-quota-planner` — precedente conceptual directo

| Campo | Valor |
|---|---|
| Licencia | MIT · Python · ~1 740 líneas · 0 estrellas · último push 2026-09-05 |

Es el proyecto conceptualmente más cercano a lo que queremos, en pequeño y solo para
Claude: un *statusline* que persiste cada lectura a disco, y un **servidor MCP** que
deriva el ritmo real de consumo y responde "¿cabe esta tarea antes de que se reinicie la
ventana?". Herramientas MCP expuestas: `quota_status`, `plan_session`, `check_budget`,
`record_task_cost`, `set_budget`, `reconcile_spend`.

Su valor es el **algoritmo**, no el código. Dos patrones directamente aprovechables:

**Ritmo de consumo.** Tasa lineal calculada *dentro de la ventana actual*, filtrando el
histórico por el mismo `resets_at` — así un reinicio no contamina la pendiente:

```python
def _rate(pts, value):
    if len(pts) < 2: return None, len(pts)
    hours = (pts[-1]["ts"] - pts[0]["ts"]) / 3600.0
    if hours < 0.02: return None, -len(pts)      # <1 min de señal
    return max((value(pts[-1]) - value(pts[0])) / hours, 0.0), len(pts)
```

El detalle fino: distingue "pocas muestras" de "poco tiempo" devolviendo el contador en
negativo, porque son problemas distintos con soluciones distintas (esperar vs. muestrear
más).

**Semilla + calibración.** Tabla de estimaciones iniciales por modelo y categoría de
tarea, sustituida por la media observada en cuanto hay `n >= 2` mediciones reales:

```python
SEED_PCT = {                       # % de ventana de 5 h
  "opus":   {"micro": 1.5, "small": 4.0, "medium": 10.0, "large": 22.0},
  "sonnet": {"micro": 0.5, "small": 1.5, "medium":  4.0, "large":  9.0},
  "haiku":  {"micro": 0.2, "small": 0.6, "medium":  1.5, "large":  3.5},
}
SEED_MIN = {"micro": 3, "small": 12, "medium": 35, "large": 80}   # minutos
```

Nunca promedia unidades distintas: `%` de ventana y `$` de API se guardan bajo claves
separadas, porque una calibración sobre suscripción no dice nada sobre una factura por
tokens. Es exactamente la disciplina que pide la Fase 5.

**Conclusión**: no adoptarlo como dependencia (proyecto de un solo autor, sin tracción,
solo Claude). Reimplementar sus dos patrones en nuestro motor, con atribución.

### 4.3 `ceptln/quota-burner` — probable "Quota Burn"

| Campo | Valor |
|---|---|
| Licencia | MIT · Python · 42 KB · 18 estrellas · último push 2026-09-08 |

No es un motor sino un **contrato de proceso**: una máquina de estados
`wake → gate → pick → claim → execute → verify → hand off` que convierte cuota sobrante en
pull requests útiles, con 19 *skills* de mantenimiento (`dead-code-sweep`, `deps-patrol`,
`test-gap-fill`, `security-fix`…). El estado vive en GitHub Issues: un *hub* con cola de
tareas, *snapshots* de medidor por proveedor, *claims* con identidad de ejecución y arrendamiento
de 4 horas, *scorecard* y *scheduler* con `ok` / `boost` / `snooze-until`.

Dos lecciones aplicables a la Fase 4, aunque su enfoque GitHub-céntrico no nos sirve:

- **La separación de responsabilidades**: "el *dispatcher* decide trabajar, el *tracker*
  posee el estado durable, los *triggers* solo invocan". Es la misma frontera que queremos
  entre motor de planificación y ejecución de agentes.
- **Los esfuerzos multi-sesión ("chantiers") requieren aprobación humana explícita**, se
  revalidan antes de cada lote, y crear un plan no otorga aprobación. Encaja con el
  principio de no actuar sin autorización.

Hay una **tensión de principios** que conviene dejar escrita: quota-burner existe para
*gastar* cuota sobrante; nuestro principio es "no consumir recursos artificialmente".
La forma correcta de integrar la idea es la inversa: el planificador detecta capacidad
que se va a perder y **propone trabajo útil ya existente en la cola**, nunca genera
trabajo para llenar el hueco.

### 4.4 Otros proyectos revisados

| Proyecto | Licencia | Valor para nosotros |
|---|---|---|
| `ccusage/ccusage` (~19 700 ★) | MIT | Histórico de tokens y coste desde los JSONL locales, con agrupación por bloques de 5 h. Candidato sólido para el histórico de la Fase 1 si no queremos escribir el parser. |
| `cobra91/better-ccusage` | MIT | Variante multiproveedor: Claude Code, Codex, OpenCode y otros. Interesante para la Fase 7. |
| `Lcharvol/Claude-God` (92 ★) | MIT · Swift | Predicción de ritmo, indicador pico/valle, mapas de calor, ROI. Buena referencia de presentación; macOS-only. |
| `egdev6/quorb` (56 ★) | MIT · Rust | Multiplataforma, multiproveedor, ritmo e histórico. Alternativa a CodexBar si hiciera falta salir de macOS. |
| `akitaonrails/ai-usagebar` (823 ★) | MIT · Rust | Widget waybar, multiproveedor. |
| `cheapbutsimilar/Agent-Meter` (10 ★) | MIT | Ritmo y coste de API, Windows. |
| `InertiaUK/claude-quota-proxy` (28 ★) | MIT | Proxy local que hace a Claude Code consciente de su propia cuota. Enfoque alternativo para la Fase 6, más invasivo que un MCP. |
| `grzegorz-raczek-unit8/claude-quota` (73 ★) | — | Plugin SwiftBar de medidores. |
| `claude-hud` (ya instalado) | — | Ya es nuestro *statusline*. Su `externalUsageWritePath` es el colector de Claude de coste cero. |
| `ItsJazii/pane` | — | CodexBar cita su implementación como referencia de la forma de respuesta de los créditos de Claude. Útil si hay que reimplementar el parser. |

**Ningún proyecto encontrado hace planificación temporal.** Todos miden, algunos
predicen el agotamiento de la ventana actual, uno (`claude-quota-planner`) responde si una
tarea cabe. Nadie asigna trabajo a ventanas futuras respetando disponibilidad personal,
dependencias entre tareas y presupuesto semanal. **Ese es el hueco real del proyecto.**

---

## 5. Qué porcentaje se resuelve reutilizando

Estimación por fase, sobre el esfuerzo de implementación:

| Fase | Reutilizable | De dónde | A construir |
|---|---|---|---|
| 1 — Monitorización | **~85 %** | `codexbar dashboard/usage/serve/guard/hooks watch`, `claude-hud` snapshot, rollout jsonl de Codex, `ccusage` | Normalización a un esquema propio, persistencia, marcas de antigüedad |
| 2 — Motor de planificación | **~10 %** | Fórmula de ritmo y patrón semilla/calibración de `claude-quota-planner` | Simulación de ventanas, asignación, modos equilibrado/intensivo/adaptativo |
| 3 — Calendario dinámico | **~0 %** | — | Todo |
| 4 — Gestión de tareas | **~15 %** | Contrato de estados de `quota-burner` como referencia de diseño | Cola, dependencias, flujo Claude→Codex, reserva para revisiones |
| 5 — Aprendizaje | **~20 %** | Patrón semilla + calibración; `ccusage` y `costs.jsonl` como señal | Atribución tarea↔consumo, márgenes de incertidumbre |
| 6 — Integración | **~40 %** | Patrón de servidor MCP; códigos de salida de `codexbar guard`; *hooks* | API y CLI propias, contrato de presupuesto |
| 7 — Segundo cerebro | **~30 %** | Web UI de `codexbar serve`, widgets, plugins de Obsidian existentes | Dashboard propio, notificaciones, integración con proyectos |

**Respuesta directa a la pregunta: alrededor de un 30–35 % del proyecto completo.**
Pero el reparto es muy desigual y es la cifra importante: **cerca del 90 % de la capa de
datos ya está resuelta y prácticamente el 0 % de la capa de planificación**. Todo el valor
diferencial del proyecto está en lo que hay que construir.

---

## 6. Alternativas arquitectónicas

### Alternativa A — Extender CodexBar

Añadir planificador y calendario dentro de `steipete/CodexBar`.

- **A favor**: acceso directo a los *fetchers*, una sola instalación, licencia MIT permisiva.
- **En contra**: Swift y macOS exclusivamente; 372 MB y ~4 900 ficheros de superficie;
  obliga a seguir su ciclo de *release* y su disciplina de pruebas; el planificador es un
  producto distinto de un medidor de barra de menús; un *fork* nos deja manteniendo
  adaptadores de decenas de proveedores que no usamos; para integrarlo con el orquestador
  haría falta de todas formas una capa aparte.
- **Veredicto**: **descartada.**

### Alternativa B — Aplicación independiente con CodexBar como dependencia *(recomendada)*

Aplicación propia que consume `codexbar dashboard` / `codexbar serve` como fuente
primaria, con respaldos nativos por proveedor.

- **A favor**: cumple "no reinventar" y "arquitectura modular"; el contrato `dashboard-v1`
  está versionado y pensado para terceros; lenguaje y plataforma libres; el motor queda
  separado de la obtención de datos y de la ejecución de agentes, tal como pide el
  principio de separación; CodexBar es sustituible sin tocar el motor.
- **En contra**: dependencia de un binario externo; el usuario debe instalarlo; el riesgo
  de los endpoints internos lo heredamos.
- **Veredicto**: **recomendada.**

### Alternativa C — Implementación nativa sin terceros

Clientes HTTP propios contra `wham/usage` y `oauth/usage`, más lectura de ficheros locales.

- **A favor**: cero dependencias, control total, funciona *headless*.
- **En contra**: reimplementar la gestión de credenciales, el acceso a Keychain, la
  rotación de tokens, la detección de reinicios sospechosos y el parseo de seis ventanas
  de Claude — todo eso es precisamente lo que CodexBar ya hizo y mantiene.
- **Veredicto**: **no como arquitectura, sí como respaldo** dentro del adaptador de la
  alternativa B. Las dos vías locales (rollout jsonl de Codex y snapshot del *statusline*
  de Claude) son gratis, oficiales u offline, y deben implementarse desde el MVP.

### Decisión propuesta

**Alternativa B con los respaldos de la C**, mediante una capa de colectores con
prioridad declarada por proveedor:

| Proveedor | Prioridad 1 | Prioridad 2 | Prioridad 3 |
|---|---|---|---|
| Claude | snapshot de `claude-hud` (oficial, sin red) | `codexbar dashboard` | `oauth/usage` propio |
| Codex | `codexbar dashboard` (único en frío) | rollout jsonl (local, sin red) | `wham/usage` propio |

Cada muestra se persiste con su `source` y su `captured_at`, y el motor nunca mezcla
fuentes sin registrar cuál usó.

---

## 7. ¿OR-Tools o heurística?

**Heurística para el MVP. OR-Tools (CP-SAT) no antes de la Fase 4.**

Razonamiento sobre el tamaño real del problema: una semana son 168 h, es decir 33,6
ventanas de 5 h, y solo dos proveedores. Si la hipótesis del 16 % semanal por ventana
completa de Codex es correcta, el presupuesto semanal **solo da para ~6,25 ventanas
completas**. El espacio de decisión del MVP es por tanto elegir ~6 franjas entre ~34,
sujeto a disponibilidad personal. Eso se resuelve con un voraz más una búsqueda local en
milisegundos, y el error de las *estimaciones* de consumo será órdenes de magnitud mayor
que el error del *optimizador*. Meter un solver ahora optimizaría con precisión datos
inventados.

OR-Tools empieza a merecer la pena cuando entren las restricciones de la Fase 4:
dependencias entre tareas, cadenas obligadas Claude→Codex→Claude, reserva de capacidad
para revisiones, varios proyectos con prioridades y ventanas de entrega. Entonces sí es un
problema de *scheduling* con precedencias y recursos acumulables, que es el terreno
natural de CP-SAT.

**Consecuencia de diseño**: el motor debe exponer el planificador detrás de una interfaz
(`Planner.plan(state, horizon, mode) -> Schedule`) con una implementación `GreedyPlanner`
en el MVP, para poder añadir `CpSatPlanner` sin tocar nada más.

---

## 8. Hallazgo clave para el motor: la ventana semanal es la restricción que manda

De la aritmética de la sección 7 se sigue el principio central del planificador, y
conviene que esté escrito antes de implementar nada:

- La ventana de 5 h **no es el recurso escaso**. Caben 33,6 por semana.
- El presupuesto semanal sí lo es: ~6 ventanas completas de Codex por semana (hipótesis).
- Por tanto **el objetivo no es "usar la ventana de 5 h cuando se abra"**, sino repartir
  ~6 ventanas saturadas a lo largo de la semana de forma que ninguna caduque sin usarse y
  que el trabajo útil disponible las llene.
- La métrica de éxito no es "% de cuota consumida", sino "% de cuota consumida en trabajo
  que querías hacer de todas formas".

Corolario, y es la distinción que pide la Fase 2: **duración de la ventana ≠ tiempo
necesario para agotarla**. Una ventana dura 5 h de reloj; saturarla puede costar 90
minutos de trabajo intenso o no lograrse en 5 h de trabajo ligero. Hay que modelar dos
magnitudes separadas por ventana: `capacidad` (% de presupuesto) y `tiempo_efectivo`
(minutos de trabajo humano para consumirla), y calibrar la segunda por observación.

Estado de la hipótesis del 16 %: **ESTIMADO, pendiente de calibrar.** La muestra real
capturada (`primary: 5 %`, `secondary: 35 %`) es un punto aislado y no permite derivar la
relación. La primera tarea de la Fase 5 es registrar pares (Δ% ventana de 5 h, Δ% semanal)
para estimar el ratio con intervalo de confianza, y hacer lo mismo con Claude, donde no
hay ninguna hipótesis de partida.

---

## 9. Arquitectura mínima viable propuesta

Sin interfaz gráfica, motor primero, cinco capas separadas.

```
                 ┌──────────────────────────────────────────────┐
                 │  cli/            typer: status, plan, tasks  │
                 │  api/            (Fase 6: MCP + HTTP)        │
                 └──────────────────┬───────────────────────────┘
                                    │
                 ┌──────────────────┴───────────────────────────┐
                 │  engine/   burn_rate · window_sim · planner  │
                 │            (GreedyPlanner | CpSatPlanner)    │
                 └──────────────────┬───────────────────────────┘
                                    │
                 ┌──────────────────┴───────────────────────────┐
                 │  store/    SQLite: samples, windows, resets, │
                 │            tasks, calibration                │
                 └──────────────────┬───────────────────────────┘
                                    │
   ┌────────────────────────────────┴────────────────────────────────┐
   │  collectors/                                                   │
   │   codexbar.py          → codexbar dashboard --format json      │
   │   claude_statusline.py → snapshot de claude-hud                │
   │   codex_rollout.py     → ~/.codex/sessions/**/rollout-*.jsonl  │
   │   (fase 2+) native_*.py → endpoints propios como último recurso│
   └────────────────────────────────────────────────────────────────┘
```

Decisiones técnicas propuestas:

- **Python 3.12**, gestionado con `uv`. Motivo: es el lenguaje de los dos precedentes
  algorítmicos, el camino más corto a un servidor MCP en la Fase 6, y el que mejor encaja
  con una integración posterior en Obsidian vía scripts.
- **SQLite** como única persistencia. Un fichero, sin servidor, consultable desde fuera,
  y suficiente para el volumen (unas pocas miles de muestras al mes).
- **Pydantic** para el modelo normalizado, con `source` y `captured_at` obligatorios en
  toda muestra y un enumerado explícito `confidence: confirmed | estimated | unknown`.
- **Typer** para la CLI.
- **Sin GUI y sin red propia en el MVP**: los endpoints internos solo se tocan si
  CodexBar falla, y nunca sin autorización explícita.
- **Ninguna acción de escritura sobre los proveedores.** El sistema no canjea reinicios,
  no activa gasto adicional y no lanza agentes. Solo lee, almacena, planifica y recomienda.

Entregables del MVP (Fase 1 + mínimo de Fase 2):

1. `aisched status` — estado real de ambos proveedores: ventanas de 5 h y semanal, % usado,
   próximo reinicio, inventario de reinicios extraordinarios si está disponible, y la
   fuente y antigüedad de cada dato.
2. `aisched collect` — una muestra de cada colector disponible a la base de datos,
   idempotente, apto para cron.
3. `aisched budget` — presupuesto semanal restante y capacidad que se perderá en el
   próximo reinicio si no se usa.
4. Tests de escenarios de consumo y reinicio con relojes congelados y fixtures reales.

---

## 10. Riesgos y mitigaciones

| Riesgo | Impacto | Mitigación |
|---|---|---|
| Cambio o cierre de los endpoints internos | Sin cuota en frío | Tres colectores por proveedor con prioridad declarada; dos de ellos locales; degradación explícita con antigüedad del dato en lugar de silencio |
| Hipótesis del 16 % equivocada | Planificación sistemáticamente sesgada | Marcarla ESTIMADO desde el día uno; calibrar en la Fase 5; márgenes de incertidumbre en toda salida del planificador |
| Reinicio semanal falso | El motor "libera" capacidad inexistente | Replicar la doble confirmación de CodexBar: no publicar un reinicio hasta dos lecturas compatibles |
| CodexBar sin instalar | MVP sin datos de Codex en frío | Colector de rollout jsonl desde el MVP; `aisched status` indica qué fuente falta y cómo instalarla |
| Sobreingeniería del optimizador | Retraso sin ganancia | Heurística primero, interfaz preparada para CP-SAT, decisión documentada |
| Consumo artificial de cuota | Contradice el objetivo | El planificador solo asigna tareas de la cola; si la cola está vacía, informa de la capacidad perdida y no propone nada |

---

## 11. Preguntas abiertas para decisión

1. **El documento `AI-Usage-Scheduler-PLAN.md` no existe.** ¿Lo aportas, o seguimos con
   el roadmap de la conversación como fuente única?
2. **"Quota Burn for T3" y "CQ" no están identificados.** ¿Son `ceptln/quota-burner` y
   alguno de los `claude-quota`, o tienes las URL exactas?
3. **Instalación de CodexBar.** Es la única vía de cuota en frío para Codex.
   ¿Lo instalo (`brew install steipete/tap/codexbar` o tarball del CLI), o prefieres que
   el MVP arranque solo con los colectores locales?
4. **Verificación en vivo de los endpoints.** La llamada a `wham/usage` con tu token local
   fue bloqueada por el clasificador de permisos. ¿Autorizas una comprobación de solo
   lectura contra tu propia cuenta, o nos quedamos con la evidencia documental?
5. **Activar el snapshot de `claude-hud`.** Es un cambio de una línea en la configuración
   del plugin y da histórico de Claude sin coste. ¿Lo configuro?
6. **Python como lenguaje del motor.** ¿Conforme, o prefieres TypeScript por afinidad con
   el resto de tu entorno?
7. **Repositorio git.** El directorio no está inicializado. ¿Creo el repositorio y la
   estructura de ramas?

---

## 12. Referencias

- `steipete/CodexBar` — MIT — https://github.com/steipete/CodexBar
  (`docs/cli.md`, `docs/dashboard-api.md`, `docs/claude.md`, `docs/codex.md`)
- `FlukRocker/claude-quota-planner` — MIT — https://github.com/FlukRocker/claude-quota-planner
- `ceptln/quota-burner` — MIT — https://github.com/ceptln/quota-burner
- `ccusage/ccusage` — MIT — https://github.com/ccusage/ccusage
- `Lcharvol/Claude-God` — MIT — https://github.com/Lcharvol/Claude-God
- `egdev6/quorb` — MIT — https://github.com/egdev6/quorb
- `InertiaUK/claude-quota-proxy` — MIT — https://github.com/InertiaUK/claude-quota-proxy
- `ItsJazii/pane` — referencia de la forma de respuesta de créditos de Claude
- `claude-hud` 0.8.0 — instalado localmente, esquema de `rate_limits` del *statusline*
- Documentación de límites de gasto de Anthropic —
  https://platform.claude.com/docs/en/manage-claude/spend-limits-api
- Autenticación de Claude Code —
  https://code.claude.com/docs/en/authentication
