# RESEARCH.md — Fase 0

Investigación y análisis de soluciones existentes para un sistema de planificación
dinámica del consumo de suscripciones de Codex y Claude Code.

- **Fecha**: 2026-12-02
- **Estado**: Fase 0 completada, pendiente de revisión y decisión de arquitectura
- **Autor**: Claude (investigación), con verificación sobre el sistema local

---

## 0. Nota previa sobre el documento de partida

El archivo `AI-Usage-Scheduler-PLAN.md` **no existe** en el sistema. La investigación se ha
realizado a partir del roadmap aportado en la conversación y de las URL que el usuario
confirmó después.

| Nombre en el plan | Estado | Repositorio |
|---|---|---|
| CodexBar | **Confirmado** | `steipete/CodexBar` |
| Quota Burn for T3 | **Confirmado** | `Nejilu/quota-burn-for-t3` |
| CQ | **No identificado** | El usuario no conserva la referencia. Ningún `cq` público trata de cuotas de IA (descartados `mozilla-ai/cq`, `baldimario/cq`, `markus-wa/cq`, `nccgroup/cq`). Se cierra como no aplicable |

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

**CONFIRMADO EN VIVO** (2026-12-02, con autorización del usuario, solo lectura). Los dos
endpoints internos funcionan directamente con el token OAuth de `~/.codex/auth.json`, sin
necesidad de CodexBar. Cabeceras: `Authorization: Bearer <access_token>`,
`chatgpt-account-id: <account_id>`, `User-Agent: codex_cli_rs/<versión>`.

`GET https://chatgpt.com/backend-api/wham/usage` → HTTP 200. Respuesta real:

```json
{
  "plan_type": "plus",
  "rate_limit": {
    "allowed": true, "limit_reached": false,
    "primary_window":   { "used_percent": 0, "limit_window_seconds": 18000,  "reset_after_seconds": 18000,  "reset_at": 1796250240 },
    "secondary_window": { "used_percent": 0, "limit_window_seconds": 604800, "reset_after_seconds": 604800, "reset_at": 1796837040 }
  },
  "model_usage": { "gpt-6-astra": { "available": true, "available_at": null, "credits_would_enable": false } },
  "credits": { "has_credits": false, "unlimited": false, "overage_limit_reached": false, "balance": "0" },
  "spend_control": { "reached": false, "individual_limit": null },
  "rate_limit_reset_credits": { "available_count": 2, "applicable_available_count": 0 }
}
```

Aporta sobre el rollout local: `limit_window_seconds`, `reset_after_seconds`,
`allowed`, `limit_reached`, `model_usage` por modelo, `spend_control` y el **resumen de
reinicios extraordinarios en la misma llamada**.

`GET https://chatgpt.com/backend-api/wham/rate-limit-reset-credits` → HTTP 200.
Inventario real:

```json
{ "credits": [
  { "id": "RateLimitResetCredit_5df272eb...", "reset_type": "codex_rate_limits",
    "is_supported_by_plan": true, "status": "available",
    "granted_at": "2026-11-12T20:10:09Z", "expires_at": "2026-12-12T20:10:09Z",
    "redeem_started_at": null, "redeemed_at": null,
    "title": "Full reset (Weekly + 5 hr)" },
  { "id": "RateLimitResetCredit_6159bcea...", "status": "available",
    "granted_at": "2026-11-26T04:53:50Z", "expires_at": "2026-12-26T04:53:50Z",
    "title": "Full reset (Weekly + 5 hr)" }
] }
```

Hechos que se derivan de esta lectura:

- Un reinicio extraordinario de Codex reinicia **ambas ventanas a la vez** ("Weekly + 5
  hr"), no solo la de 5 horas.
- La caducidad es de **30 días exactos desde la concesión**.
- `status` tiene al menos los valores `available`, y los campos `redeem_started_at` /
  `redeemed_at` permiten distinguir canjeado de en curso.
- El usuario tiene **2 reinicios disponibles**, con caducidades 2026-12-12 y 2026-12-26.

**Consecuencia arquitectónica: CodexBar deja de ser necesario.** Un cliente HTTP propio
de dos endpoints obtiene más datos que el contrato `dashboard-v1` y sin dependencia
externa. CodexBar pasa de dependencia a referencia de implementación.

**No verificado y prohibido verificar**: la ruta de canje. Ni este proyecto ni CodexBar
canjean reinicios. `quota-burn-for-t3` advierte además que la ruta real de canje de
ninguno de los dos proveedores está validada de extremo a extremo.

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

**CONFIRMADO EN VIVO** (2026-12-02 18:33 local). Activado el volcado, el fichero aparece a
los pocos segundos con el esquema esperado:

```json
{
  "updated_at": "2026-12-02T17:33:47.528Z",
  "five_hour": { "used_percentage": 21, "resets_at": "2026-12-02T21:50:00.000Z" },
  "seven_day": { "used_percentage": 30, "resets_at": "2026-12-03T03:00:00.000Z" }
}
```

Dos observaciones del dato real:

- El snapshot escrito usa **ISO-8601 en los dos bloques**, mientras el JSON de stdin del
  *statusline* usa epoch en `five_hour`/`seven_day` e ISO en `model_scoped`. El colector
  tiene que aceptar ambos formatos en cualquier campo.
- `model_scoped` no aparece: el servidor no devolvió ventanas por modelo en esa lectura.
  Su ausencia **no** significa que no haya límites por modelo, solo que no se reportaron.
- **A diferencia de Codex, la ventana semanal de Claude sí tiene un ancla fija.** Con 30 %
  consumido, el reinicio estaba fijado para 2026-12-03 04:00 local, a 9,4 horas. La ventana
  está iniciada, así que su `resets_at` es una fecha real.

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

**CONFIRMADO EN VIVO** (2026-12-02 18:40 local, Keychain autorizado por el usuario).
`GET https://api.anthropic.com/api/oauth/usage?cedar_ember=1` → HTTP 200.
Credenciales en el Keychain, servicio `Claude Code-credentials`, bloque `claudeAiOauth`
(`accessToken`, `expiresAt`, `scopes`, `subscriptionType`, `rateLimitTier`).
Plan real: **Claude Pro**, `rateLimitTier: default_claude_ai`. Los *scopes* del token
incluyen `user:profile`, requisito del endpoint.

**El `User-Agent` es un requisito funcional, no cosmético.** Con
`claude-cli/2.1.0 (external, cli)` la respuesta trajo
`cedar_ember.eligible: false` con `ineligible_reason: "cli_version"`. Repitiendo con la
versión real instalada (`claude-cli/2.1.334 (external, cli)`) la misma petición devolvió el
inventario completo. El colector debe detectar la versión de Claude Code en ejecución, no
fijarla.

Datos que el endpoint aporta y el snapshot del *statusline* no:

- **`utilization_precise`** — precisión decimal: 23,6 % y 30,4 % frente a los 24 y 31
  enteros. **Corrige la limitación de granularidad** que se había anotado en la
  sección 3: la precisión fina existe, solo que no en el *statusline*.
- **`limits[]`** — forma canónica de las ventanas, con `kind`, `group`, `percent`,
  `percent_precise`, `severity`, `scope` y `is_active`.
  La captura completa anonimizada del 2026-12-02 usa `session` con `group: session`
  para 5 h y `weekly_all` con `group: weekly` para la semanal general.
- **`seven_day_breakdown`** — `window_started_at` (el ancla real de la ventana semanal) y
  reparto del consumo por producto: `claude_code` 96 % del uso y 30 % del límite.
  Es la señal de atribución que necesita la Fase 5.
- **`cedar_ember`** — el inventario de reinicios.
- `extra_usage` / `spend` — límite mensual de 20,00 EUR, desactivado (`out_of_credits`).

Estado real en esa lectura:

| Ventana | `utilization` | `utilization_precise` | Reinicio |
|---|---|---|---|
| `five_hour` | 24 | 23,6 | 2026-12-02 22:50 local |
| `seven_day` | 31 | 30,4 | 2026-12-03 04:00 local |

`seven_day_opus`, `seven_day_sonnet`, `seven_day_cowork` y `seven_day_oauth_apps` llegaron
en `null`: en plan Pro no hay ventanas por modelo en este momento. Su ausencia no prueba
que no existan.

**Inventario de reinicios de Claude, confirmado:**

```json
{ "eligible": true, "at_limit": false, "cooldown_until": null,
  "weekly_resets_at": "2026-12-03T03:00:00+00:00",
  "grants": [{
    "id": "full-reset-2611",
    "label": "One full limit reset (November 2026)",
    "resets_total": 1, "resets_left": 1,
    "starts_at": "2026-11-10T21:30:00+00:00",
    "ends_at":   "2026-12-10T22:00:00+00:00",
    "clears": ["five_hour", "seven_day", "seven_day_overage_included"],
    "paused": false, "usable_now": true, "use_requires_limit": false,
    "percent_used": { "five_hour": 24, "seven_day": 31 },
    "type": "full", "gives_back_weekly": false
  }] }
```

**`use_requires_limit: false` es la diferencia clave con Codex.** El reinicio de Claude se
puede canjear sin haber agotado la cuota; el de Codex no era aplicable con las ventanas a
cero (`applicable_available_count: 0`). Pero la conclusión económica es la misma, y es más
importante que la técnica: canjear con un 31 % consumido devuelve 100 %, así que la ganancia
neta son 31 puntos; canjear al 100 % devuelve 100 puntos. **La fase de gasto previo es
obligatoria en Codex por técnica y en Claude por aritmética.** Se canjea lo más tarde y lo
más lleno posible.

**DOCUMENTADO — detalle adicional de los reinicios de Claude.** Son los *Limit Reset Credits*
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

### 2.4 Mecánica de las ventanas: dos hallazgos que cambian el modelo

**CONFIRMADO. La ventana se ancla al primer uso, no al calendario.** En la lectura en vivo,
con `used_percent: 0`, los dos `reset_after_seconds` eran **exactamente la duración
completa de la ventana** (18 000 s y 604 800 s) y `reset_at` era simplemente
"ahora + duración". Es decir: cuando no hay consumo, la ventana **no ha empezado** y el
`reset_at` reportado es un valor provisional, no una fecha real.

Implicaciones para el motor:

- No existe "el día en que se reinicia la cuota semanal" mientras no haya consumo. El reloj
  arranca con la primera petición.
- Un `reset_at` leído con `used_percent == 0` **no debe persistirse como fecha de reinicio**.
  Hay que marcarlo como ventana no iniciada.
- Esto da un grado de libertad al planificador que no existía en el modelo inicial: hasta
  cierto punto se **elige** cuándo empieza la semana, retrasando el primer uso.

**CONFIRMADO. Un reinicio extraordinario solo es aplicable si hay cuota que reiniciar.**
La respuesta traía `available_count: 2` pero `applicable_available_count: 0`, con ambas
ventanas al 0 %. Un reinicio guardado existe y no caduca por ello, pero **no se puede
canjear sobre una cuota vacía**: no hay nada que reiniciar.

Implicación central, y es la que explica el problema real del usuario: **para aprovechar un
reinicio extraordinario hay que gastar primero la cuota.** La secuencia obligada es
`gastar → canjear → volver a gastar`, y las tres etapas tienen que caber antes de la
caducidad del reinicio. Un reinicio se pierde no por olvidarse de canjearlo, sino por no
haber dejado tiempo para las dos fases de gasto.

De aquí sale el requisito del **motor de caducidades** (sección 8.1).

---

### 2.5 Varias cuentas en el mismo equipo

**CONFIRMADO leyendo el binario instalado** de Claude Code
(`~/.local/share/claude/versions/2.1.334`). La función que construye el nombre del servicio
del Keychain:

```js
var DUe = "-credentials";
function C8(e = "") {
  let t = process.env.CLAUDE_SECURESTORAGE_CONFIG_DIR,
      n = t !== void 0 ? !t : !process.env.CLAUDE_CONFIG_DIR,   // ¿directorio por omisión?
      o = t !== void 0 ? t.normalize("NFC") : rt(),             // directorio de config
      r = n ? "" : `-${G("sha256").update(o).digest("hex").substring(0, 8)}`;
  return `Claude Code${gn().OAUTH_FILE_SUFFIX}${e}${r}`;
}
```

Con `CLAUDE_CONFIG_DIR` definido, el servicio lleva un sufijo con los 8 primeros caracteres
hexadecimales del sha256 del directorio normalizado en NFC. Sin la variable, no hay sufijo:
de ahí el `Claude Code-credentials` actual. El atributo `acct` de la entrada **no** identifica
la cuenta: es el usuario de Unix (`acct="<usuario de Unix>"`, comprobado).

Vectores de prueba:

| `CLAUDE_CONFIG_DIR` | Servicio |
|---|---|
| (sin definir) | `Claude Code-credentials` |
| `/home/usuario/.claude-cliente` | `Claude Code-credentials-c0ea7e44` |
| `/home/usuario/.claude-trabajo` | `Claude Code-credentials-0b347b51` |

Consecuencias: dos cuentas de Claude conviven sin colisión; **no hacen falta**
`realiti4/claude-swap` ni `dhkts1/teamclaude-rs`, que intercambian la credencial activa; no
hace falta guardar ni refrescar *refresh tokens* propios, y desaparece el riesgo de tumbar la
sesión de Claude Code por rotación. `claude setup-token` sigue sin servir: solo da *scope*
`user:inference`.

**Codex**: `CODEX_HOME`, un directorio por cuenta con su `auth.json`. CONFIRMADO: la cadena
está presente en el binario nativo.

**Preparado en el equipo del usuario** (2026-12-02): `~/.claude-cliente/` con `settings.json`
copiado, `plugins` enlazado al directorio principal y su propio volcado de `claude-hud` a
`~/.local/share/aisched/claude-cliente-usage.json`; alias `claude-cliente` en `~/.zshrc`. Falta
solo el inicio de sesión cuando llegue la cuenta.

---

### 2.6 El proveedor puede reiniciar la semana por su cuenta (observado el 2026-12-03)

**CONFIRMADO en este equipo.** La ventana semanal de Codex se reinició sola, sin canje de un
reinicio extraordinario y sin ningún aviso.

| Momento | Ventana semanal | Reinicio previsto | Inventario de reinicios |
|---|---|---|---|
| Antes (2026-12-02) | 13 % | 2026-12-09 18:44 | 2 disponibles |
| 2026-12-03, entre 04:47 y 08:41 | **0 %, sin iniciar** | — (ventana no iniciada) | **2 disponibles, sin cambio** |
| Al volver a usarlo (2026-12-05) | arranca de nuevo | 2026-12-12 16:37 | 2 disponibles |

Que el inventario no cambiara es la prueba de que no fue un canje: un canje consume una
unidad. Y la ventana quedó **sin iniciar**, coherente con §2.4: volvió al estado previo al
primer uso, con `reset_at` provisional.

**Qué funcionó bien.** El detector de canjes (`internal/engine/plan/redeem.go`) **no** lo tomó
por un canje, porque exige que la ventana estuviera por encima del 90 % antes de la caída. No
se escribió nada en `learned.json`: no se aprendió un dato falso. La regla de "dos lecturas
compatibles antes de publicar un salto a casi cero" (`AGENTS.md`, reglas de datos) hizo su
trabajo.

**Qué implica para el motor.**

- La fecha de reinicio semanal es una **predicción del proveedor, no un compromiso**. Puede
  adelantarse sin motivo visible desde el cliente.
- Un plan de caducidades construido sobre esa fecha tiene una fuente de error que el modelo no
  representa hoy. Al adelantarse el reinicio, los canjes previstos se mueven y una semana que
  iba a perder cuota deja de perderla, **en silencio**.
- Hace falta distinguir tres cosas que hoy se parecen en los datos: reinicio natural a su
  hora, canje de un reinicio extraordinario, y **reinicio anticipado del proveedor**. Las dos
  primeras ya se distinguen; la tercera no tiene representación.
- Tarea `C-4` en `TASKS.md`: evento `early_reset` cuando la semanal cae a casi cero, el
  inventario no cambia y faltaban más de 2 h para el reinicio previsto, con aviso informativo
  al usuario.

**Causa desconocida.** No se sabe si fue un ajuste del proveedor, un cambio de plan o un
incidente. No se especula: queda registrado como comportamiento observado una vez. Si vuelve a
ocurrir, hay que anotar la fecha aquí y revisar si es periódico.

### 2.7 El reinicio semanal natural no reinicia la ventana de 5 h (verificado el 2026-12-10)

Pregunta de `C-25`: cuando la semanal se reinicia a su hora con una sesión de 5 h en curso,
¿se reinicia también la sesión? Hasta ahora el motor suponía que sí (`timeline.go`), y ese
supuesto no estaba en ningún sitio.

Se revisó una copia de solo lectura de `aisched.db` (del 2 al 10 de diciembre, todas las
cuentas) y los rollouts de Codex (del 30 de noviembre al 10 de diciembre, 2.746 bloques
`rate_limits`). Horas en UTC.

- **Claude: no la reinicia. CONFIRMADO, con una sola observación.** El 2026-12-03 a las 03:00,
  la semanal de `personal-claude` se reinició a su hora: pasó de 50,4 % a 0 y su `resets_at`
  saltó al 10-dic a las 03:00. La sesión estaba al 85 % con `resets_at` a las 03:40, y en la
  lectura siguiente (03:00:27) seguía al 86,4 % con el **mismo** `resets_at`. Subió hasta el
  98,2 % y volvió a 0 a las 03:40, a su hora. Lo consumido después de las 03:00 ya contó en la
  semana nueva. No hay canjes de Claude en el inventario que lo expliquen. El otro reinicio
  natural observado, el 2026-12-10 a las 03:00, coincidió con el vencimiento de la sesión y no
  permite distinguir.
- **Codex: DESCONOCIDO.** El histórico no tiene ningún reinicio semanal natural. Todos fueron
  anticipados (§2.6) o son compatibles con un canje, así que ninguna semana de Codex ha llegado
  a su fecha anunciada. Mientras no se observe uno, se toma el supuesto conservador: **no la
  reinicia**.
- **Pendiente:** volver a comprobarlo en el primer reinicio natural de Codex con una sesión
  empezada. El de `personal-codex` está previsto para el 2026-12-12 a las 15:37 UTC.

**Consecuencia.** Si `FillTime` es menor que la duración de la ventana, el supuesto antiguo
deja meter más puntos en una ventana de 5 h de los que caben. Se corrige en `C-25`.

### 2.8 Un canje de Claude no mueve el ancla semanal (confirmado el 2026-12-10)

**CONFIRMADO en este equipo, con una observación y tres fechas coherentes.** `personal-claude`
canjeó su reinicio completo el 2026-12-10 a las 20:40 UTC. El consumo cayó a cero en las dos
ventanas, pero el `resets_at` semanal **no se movió**.

| 2026-12-10, UTC | Sesión | `resets_at` sesión | Semanal | `resets_at` semanal | Inventario |
|---|---|---|---|---|---|
| 20:39:34 | 100 % | 2026-12-11T01:00 | 52,4 % | 2026-12-17T03:00 | 1 disponible |
| 20:44:34 | 1,5 % | **2026-12-11T01:40** | **0 %** | **2026-12-17T03:00** | **0** |

Las dos lecturas son de `claude-api`. El canje está probado por el inventario, que baja de 1 a 0
en el mismo intervalo: el crédito era `full-reset-2611`, «One full limit reset (November 2026)»,
scope `session` + `weekly`, y **caducaba ese mismo día a las 22:00**. Se canjeó 1 h 20 min antes
de perderlo, con la semanal al 52,4 %, no cerca del 100 %.

**Los dos efectos son distintos:**

- **La sesión sí se re-ancla.** Se abrió una ventana de 5 h nueva a las 20:40, y su `resets_at`
  pasó de las 01:00 a las 01:40. La anterior estaba al 100 % y no vencía hasta las 01:00.
- **La semanal no.** Su `resets_at` siguió en el 17-dic a las 03:00, el mismo valor que ya daba
  antes del canje.

**Por qué.** El ancla semanal de Claude es un **calendario fijo**, no `inicio + 7 días`. Las tres
fechas observadas hasta hoy son jueves a las 03:00 UTC: el 3-dic a las 03:00 reinició y saltó al
10-dic a las 03:00 (§2.7), y el ancla vigente es el 17-dic a las 03:00. Un canje pone el consumo
a cero dentro de la semana natural en curso; no empieza una semana nueva.

**Consecuencia para el motor, y defecto que provocó.** La guarda monotónica del monitor supone
que dentro de la misma ancla el consumo no puede bajar. Para la semanal de Claude ese supuesto es
falso por construcción. El resultado real: desde las 20:44:34 del 10-dic **todas** las muestras de
`personal-claude` se descartaron con el motivo `usage decreased in the same window (weekly/all:
52.4% to 0%)`, incluidas las de `claude-api`, y la cuota publicada se quedó congelada en la
lectura de las 20:39:34 (sesión 100 %, semanal 52,4 %) hasta el 17-dic a las 03:00, cuando
cambiaría el ancla. Es determinista, no un estado en memoria: cada proceso reconstruye el ancla
replayando el histórico (`cmd/aisched/observations.go`). Se corrige en `C-28`, bajo `ADR-008`.

**Y el canje no quedó registrado.** `DetectRedemptions` (`internal/engine/plan/redeem.go`) exige
que la semanal estuviera por encima del 90 % antes de la caída, umbral heredado de §2.6 para no
confundir un reinicio espontáneo del proveedor con un canje. Este canje se hizo al 52,4 % porque
el crédito caducaba, así que no lo detecta. El inventario que baja exactamente en 1 ya es
evidencia más fuerte que ese umbral, y es la misma que descartó el falso canje de §2.6, donde el
inventario no cambió.

**Pendiente:** confirmarlo en el siguiente canje de Claude. Si alguna vez el ancla semanal sí se
mueve en un canje, se anota aquí con la fecha y se revisa `ADR-008`.

### 2.9 El snapshot de `claude-hud` no es una serie temporal (medido el 2026-12-12)

**CONFIRMADO.** El fichero que escribe `claude-hud` no es la serie de mediciones de una cuenta:
es **la última escritura de cualquier sesión de esa cuenta**, y varias sesiones escriben sobre el
mismo fichero.

Lo que hace `claude-hud` 0.8.0, leído en su código (`src/stdin.ts` y `src/external-usage.ts`):

- Copia `rate_limits.seven_day.used_percentage` del JSON de stdin del statusline **tal cual**,
  redondeado a entero. No elige entre ventanas ni mezcla ámbitos.
- `updated_at` es la **hora de escritura**, no la hora de la medición.
- ~~Cada proceso tiene su propio límite de escritura de 30 s~~ **Corregido el 2026-12-13, leído
  en `shouldWriteSnapshot`:** el límite de 30 s (`EXTERNAL_USAGE_WRITE_THROTTLE_MS`) no es por
  proceso, sino por el `mtime` del fichero, y **solo se aplica cuando el contenido no cambia**. Si
  el contenido nuevo difiere del escrito, ignorando `updated_at`, se escribe en el acto. Dos
  sesiones con valores distintos se pisan el fichero en cada refresco del statusline, que aquí
  es cada 5 s (`refreshInterval: 5`).
- La ruta sale del `CLAUDE_CONFIG_DIR` de cada sesión. Comprobado en este equipo:
  `~/.claude/claude-hud.json` escribe `claude-usage.json` y `~/.claude-diego/claude-hud.json`
  escribe `claude-diego-usage.json`. **No hay cruce entre cuentas**: las dos cuentas están bien
  separadas.
- **Corrección del 2026-12-13.** La comprobación anterior no incluyó los perfiles de Orca, que
  tienen su propio `CLAUDE_CONFIG_DIR`. El perfil `f7d341be…`, con sesión de la cuenta del cliente,
  escribía en `claude-usage.json`, el fichero de `personal-claude`, desde el 2026-12-10. El usuario
  autorizó corregirlo y ya escribe en `claude-diego-usage.json`. **No hubo contaminación
  observable**: el 11-dic la semanal del cliente tenía ancla el 13-dic a las 02:00 y un 16 %, y en
  el histórico de `personal-claude` no hay ninguna semanal de `claude-hud` con esa ancla. La serie
  de abajo es, por tanto, de la cuenta personal. Hay que revisar cada perfil nuevo de Orca.

Serie semanal medida de `personal-claude` el 2026-12-11, toda con la misma ancla
(17-dic a las 03:00) y toda de `claude-hud`, horas UTC:

| 16:57 | 17:21 | 17:22 | 17:27 | 17:32 | 17:36 | desde entonces |
|---|---|---|---|---|---|---|
| 0 % | 19 % | 26 % | 13 % | 13 % | 0 % | 0–1 % |

El consumo semanal de una cuenta no puede subir a 26, bajar a 13 y volver a 0 en 39 minutos sin
ningún reinicio. Lo que varía no es el consumo: es **qué sesión escribió la última**.

**CONFIRMADO el 2026-12-13, medido en vivo (paso 1 de `C-29`).** Cada sesión de Claude Code
renderiza su statusline con los `rate_limits` de **su propia última respuesta**. Una sesión parada
los sigue enviando sin cambios en cada refresco, y `claude-hud` los escribe encima de los de una
sesión al día.

*Montaje.* Con autorización del usuario, el `statusLine.command` de los dos directorios de
configuración de `personal-claude` pasó temporalmente por un envoltorio. Ese envoltorio anotaba la
hora, el `session_id` y los `rate_limits` de cada refresco, y después ejecutaba `claude-hud` sin
cambios. Un vigilante anotaba cada contenido nuevo de `claude-usage.json`. Hubo tres sesiones de
la misma cuenta entre las 18:34 y las 18:55 UTC: A, abierta y parada tras sus primeras respuestas;
B, trabajando de forma continua; y C, la sesión de Claude de este repositorio, parada mientras
duró la prueba. La configuración se restauró al terminar.

| Sesión | Último cambio antes de 18:55 | Lo que siguió enviando | Lo real (`claude-api`) a las 18:50 |
|---|---|---|---|
| A, parada | 18:39:45 | sesión 23 %, semanal 6 %, cada 5 s durante 16 min | sesión 25,3 %, semanal 6,6 % |
| C, parada | 18:37:36 | sesión 22 %, semanal 6 %, cada 5 s durante 18 min | |
| B, trabajando | 18:46:43 | sesión 25 %, semanal 7 % | |

- A y C se pusieron al día **en cuanto recibieron una respuesta** (A a las 18:55:35 y C a las
  18:55:42), sin pasar por valores intermedios.
- Entre las 18:46:43 y las 18:55:35 el fichero cambió **244 veces en 9 minutos**, alternando
  22/6, 23/6 y 25/7. La semanal **bajó de 7 a 6 en 106 de esos cambios**.
- `claude-api` no registró ninguna bajada en ese intervalo. Además, `aisched` no guardó ninguna
  muestra de `claude-hud` mientras la API respondía, así que el problema solo aparece con la API
  caída.
- Una sesión recién abierta envía `rate_limits: null` en su primer refresco y, 5 s después, ya
  tiene los valores actuales, antes de que el usuario escriba nada. No se ha determinado de dónde
  los saca.

**Explicación retroactiva del 11-dic, CONFIRMADA contra el histórico.** Los tres valores anómalos
coinciden con la semanal real de `claude-api` del 10-dic, **antes del canje**: 13 % entre las
04:39 y las 07:57, 19 % entre las 08:39 y las 09:04, y 26 % entre las 09:40 y las 15:05 UTC. Eran
sesiones paradas desde la mañana del 10-dic que, un día después, seguían enviando su última
semanal anterior al canje.

**Consecuencia para el motor.** Dentro de una misma ancla, el consumo semanal solo sube. Por eso,
**sin canje de por medio, el máximo entre sesiones es el valor más reciente**, y la guarda
monotónica que lo retiene acierta. **Después de un canje de Claude**, que pone el consumo a cero
sin mover el ancla semanal (§2.8), las sesiones paradas siguen enviando valores previos al canje,
más altos que el real, y el máximo deja de ser el dato bueno. Ahí la guarda retiene un valor falso
hasta que llega una fuente de más rango (`ADR-009`) o cambia el ancla. El `updated_at` sigue sin
servir para desempatar. Lo que distingue una lectura vieja de una nueva **no está en el fichero**:
es el momento de la última respuesta de la sesión, y `claude-hud` no lo escribe. Esto refuerza
`F1-12`: la API es la única fuente de Claude que se puede ordenar en el tiempo. El paso 2 de `C-29`
decide cómo representarlo.

**PROBABLE, medido en el histórico el 2026-12-13: una instantánea sin ventana de 5 h viva viene de
una sesión parada.** De 196 muestras semanales de `claude-hud` de `personal-claude`, 106 traen la
ventana de 5 h con su reinicio en el futuro, 90 no traen ventana de 5 h y **ninguna** la trae con el
reinicio ya pasado. Cruzadas con la lectura de `claude-api` de los 10 minutos anteriores:

| Instantánea de `claude-hud` | Con lectura de la API cercana | Semanal a más de 1,5 puntos de la API |
|---|---|---|
| con ventana de 5 h viva | 67 | 7 (10 %) |
| sin ventana de 5 h | 14 | 13 (93 %) |

En 10 de esas 14, la API tenía una ventana de 5 h activa en ese momento. Una sesión al día la
habría enviado, así que la instantánea venía de una sesión cuya última respuesta era anterior. Los
tres valores anómalos del 11-dic (13, 19 y 26 %) llegaron sin ventana de 5 h, y las primeras
lecturas buenas de esa tarde, desde las 17:38, ya la traían. El mecanismo no está confirmado:
falta ver que Claude Code deje de enviar `five_hour` cuando vence la ventana de una sesión parada.
Pero la señal separa las dos poblaciones, y es lo único del fichero que acota cuándo se midió.

Pendiente, sin confirmar: con la API entre el 6,4 % y el 6,6 %, B envió un 7 % de semanal. Puede
ser redondeo de un valor real de 6,5 % o más, entre dos lecturas de la API separadas por 5
minutos, o que el valor de stdin no coincida con el de `oauth/usage`. No cambia ninguna decisión.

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

### 4.3 `Nejilu/quota-burn-for-t3` — "Quota Burn for T3", el precedente más cercano al objetivo real

| Campo | Valor |
|---|---|
| Licencia | MIT · JavaScript (React + Node + SQLite) · 159 KB · 0 estrellas · último push 2026-10-16 |

Compañero de [T3 Code](https://github.com/pingdotgg/t3code) que **programa objetivos
alrededor de los reinicios de cuota**. Es el único proyecto encontrado que resuelve
exactamente el problema del usuario, y además con Codex y ChatGPT Plus como objetivo
primario. Modo **Observación** por defecto: calcula decisiones sin lanzar trabajo ni usar
reinicios.

**De aquí viene la cifra del 16 %.** El proyecto documenta sus valores por omisión como
**16 puntos semanales por ventana de Codex** y **13 por ventana de Claude**, y dice
literalmente que son estimaciones ajustables, no garantías del proveedor, y que *"no existe
un ratio universal del 13 % verificado para Claude"*. Confirma el nivel **ESTIMADO** que ya
teníamos para el 16 % y aporta un punto de partida para Claude, igualmente estimado.

**Su bucle de decisión es el algoritmo que necesitamos.** Reproducido de
`docs/CONFIGURATION.md`:

1. Comprobar modo global, política de cuenta, objetivo seleccionado y validez de la cuota.
2. Restar la reserva semanal a la cuota semanal restante.
3. Proyectar capacidad desde la sesión actual hasta la fecha límite relevante (reinicio
   semanal, o una fecha límite anterior), truncando cada ventana proyectada en ese límite.
4. Limitar cada sesión proyectada por su reserva **y por el tiempo disponible**.
   Convertir tiempo en puntos semanales con
   `puntos_por_ventana / minutos_para_llenar_una_ventana`. Una sesión final de 15 minutos
   no cuenta como ventana completa.
5. **Encontrar el arranque más tardío que aún deja capacidad proyectada suficiente para
   gastar el presupuesto.** Restarle el margen de antelación. Si la capacidad ya es
   insuficiente, arrancar en cuanto el resto de comprobaciones lo permita.
6. Mientras hay trabajo, vigilar reservas y frescura. Al llegar a la reserva de sesión,
   parar y esperar cuota fresca; al llegar a la semanal, parar hasta el siguiente
   presupuesto o reinicio.

El paso 5 es exactamente la pregunta del usuario: *"¿cuál es el punto más límite para
activar un reinicio y que dé tiempo a gastarlo del todo?"*.

Sus valores por omisión, utilizables como semilla:

| Ajuste | Por omisión |
|---|---|
| Cuota semanal a reservar | 10 % restante |
| Cuota de sesión a reservar | 5 % restante |
| Tiempo para llenar una ventana completa | 60 minutos |
| Antelación sobre la fecha límite | 60 minutos |
| Refresco de cuota | 60 segundos (configurable 30–600) |
| Uso automático de reinicios extraordinarios | **desactivado** |

Modos de programación: `Automático`, `Campaña inmediata`, `Campaña programada`,
`Antes de un reinicio planificado` (con fecha límite elegida, por ejemplo antes de que
caduque un reinicio manual) y `Probar un turno`.

Reglas de reinicios extraordinarios: siempre opt-in, por acción manual confirmada o por
regla explícita de campaña; las reglas admiten hora, proximidad de caducidad, umbral de
cuota restante, máximo de créditos a usar y créditos a conservar. *"Ningún reinicio se
canjea como efecto secundario de la instalación."* Y una advertencia importante: *"la ruta
real de canje de ninguno de los dos proveedores ha sido validada de extremo a extremo"*.

**Por qué no lo adoptamos tal cual**:

- Requiere **T3 Code** como ejecutor y exige desactivar su `autoResumeLimitedThreads`.
  El usuario orquesta con Claude Code y Codex CLI, no con T3.
- **Ejecuta** el trabajo: lanza objetivos para gastar cuota. Nuestro proyecto es una capa de
  planificación que no ejecuta nada, y el principio es proponer trabajo útil ya existente
  en la cola, no generar trabajo para llenar el hueco.
- Windows primero, con lanzadores `.cmd`; en macOS no hay ruta soportada.
- Soporte de Claude declarado **experimental**: *"el mapeo de cuota y la programación
  tienen pruebas simuladas; la ejecución real y los créditos de reinicio no se han validado
  de extremo a extremo"*.
- No aprende el ritmo de consumo: *"the calculation ... does not learn a usage rate
  automatically"*. Nuestra Fase 5 sí debe hacerlo.

**Qué reutilizamos**: el bucle de decisión de los pasos 2 a 5, los valores semilla de la
tabla anterior, el concepto de reserva de sesión y semanal, el modo Observación como
estado inicial seguro, y las reglas de opt-in de reinicios. Todo reimplementado, con
atribución.

### 4.4 `ceptln/quota-burner` — máquina de estados de cola de tareas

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

### 4.5 Otros proyectos revisados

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

Revisada tras confirmar en vivo los endpoints de Codex y analizar `quota-burn-for-t3`.
"Reutilizable" significa aquí **conocimiento, esquemas y algoritmos ya resueltos**; solo en
la Fase 1 hay además código ejecutable aprovechable sin escribirlo.

| Fase | Reutilizable | De dónde | A construir |
|---|---|---|---|
| 1 — Monitorización | **~70 %** | Esquemas de endpoint confirmados en vivo, snapshot de `claude-hud` (código real, cero trabajo), rollout jsonl, `ccusage` | Cliente HTTP propio, normalización, persistencia, marcas de antigüedad |
| 2 — Motor de planificación | **~45 %** | Bucle de decisión y valores semilla de `quota-burn-for-t3`; fórmula de ritmo de `claude-quota-planner` | Motor de caducidades de reinicios, modos equilibrado/intensivo/adaptativo, varias ventanas por día |
| 3 — Calendario dinámico | **~10 %** | Modos de campaña de `quota-burn-for-t3` | Disponibilidad personal, horario diario y semanal, recálculo |
| 4 — Gestión de tareas | **~15 %** | Máquina de estados de `ceptln/quota-burner` como referencia | Cola, dependencias, flujo Claude→Codex, reserva para revisiones |
| 5 — Aprendizaje | **~20 %** | Patrón semilla + calibración; `ccusage` y `costs.jsonl` como señal | Atribución tarea↔consumo, márgenes de incertidumbre |
| 6 — Integración | **~30 %** | Patrón de servidor MCP; códigos de salida de `codexbar guard` como modelo de contrato | API, CLI y MCP propios |
| 7 — Segundo cerebro | **~25 %** | Plugins de Obsidian existentes, patrones de dashboard | Dashboard propio, notificaciones, integración con proyectos |

**Respuesta directa a la pregunta: alrededor de un 35 % del proyecto completo.**

El reparto es lo importante y ha cambiado respecto a la primera estimación:

- **La capa de datos está resuelta como conocimiento, no como dependencia.** Al confirmar
  en vivo los dos endpoints de Codex, CodexBar deja de hacer falta: lo que aporta son los
  esquemas, y ya los tenemos. La única pieza de código de terceros que usamos sin escribirla
  es el volcado de cuota de `claude-hud`, que ya está instalado.
- **El motor de planificación sube del 10 % al 45 %**: `quota-burn-for-t3` resuelve el
  cálculo del arranque más tardío, que era el núcleo del problema.
- **Lo que sigue sin existir en ningún sitio** es el motor de caducidades de reinicios
  extraordinarios (sección 8.1), la calibración automática del ritmo, la disponibilidad
  personal y la cola de tareas con dependencias. Ahí está el valor diferencial.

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

### Alternativa B — Aplicación independiente con CodexBar como dependencia

Aplicación propia que consume `codexbar dashboard` / `codexbar serve` como fuente
primaria, con respaldos nativos por proveedor.

- **A favor**: el contrato `dashboard-v1` está versionado y pensado para terceros.
- **En contra, y es decisivo tras la verificación en vivo**: el contrato `dashboard-v1`
  es *display-oriented* y aplana datos que necesitamos. La llamada directa devuelve
  `limit_window_seconds`, `reset_after_seconds`, `applicable_available_count`,
  `model_usage` y el inventario completo de reinicios con `granted_at`, `expires_at`,
  `status`, `redeem_started_at` y `redeemed_at`. CodexBar expone de eso un resumen
  (`N disponibles`, próxima caducidad), que es insuficiente para el motor de caducidades.
  Añade además un binario de 372 MB, una instalación extra y una indirección.
- **Veredicto**: **descartada como dependencia. Conservada como referencia de
  implementación**, que es su aportación real: los esquemas, el orden de precedencia de
  fuentes de Claude y la salvaguarda de reinicios dudosos.

### Alternativa C — Implementación nativa *(recomendada)*

Clientes HTTP propios contra `wham/usage`, `wham/rate-limit-reset-credits` y
`oauth/usage`, más las dos fuentes locales.

- **A favor**: **verificada en vivo y funcionando** (sección 2.1); obtiene estrictamente
  más datos que cualquier intermediario; cero dependencias; funciona *headless*; un solo
  binario que el usuario puede poner en cron.
- **En contra**: hay que implementar la lectura de credenciales de `~/.codex/auth.json` y
  del Keychain de Claude, y asumir el riesgo de que los endpoints cambien.
- **Mitigación del riesgo**: dos fuentes locales de respaldo que no dependen de ningún
  endpoint — el rollout jsonl de Codex y el snapshot del *statusline* de Claude, este
  último un mecanismo oficial y soportado.
- **Veredicto**: **recomendada.**

### Decisión propuesta

**Alternativa C**, con una capa de colectores de prioridad declarada por proveedor:

| Proveedor | Prioridad 1 | Prioridad 2 | Prioridad 3 |
|---|---|---|---|
| Codex | `wham/usage` + `wham/rate-limit-reset-credits` (verificados) | rollout jsonl (local, sin red) | — |
| Claude | snapshot de `claude-hud` (oficial, sin red, ya activado) | `oauth/usage` con `cedar_ember` — única vía para los reinicios extraordinarios | CLI PTY |

Cada muestra se persiste con su `source` y su `captured_at`, y el motor nunca mezcla
fuentes sin registrar cuál usó. CodexBar no se instala.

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

Estado de la hipótesis del 16 %: **ESTIMADO, pendiente de calibrar.** Procede de los
valores por omisión de `quota-burn-for-t3`, que la declara explícitamente como estimación
ajustable y no como ratio del proveedor. Su equivalente para Claude es 13, con la misma
advertencia. La muestra real capturada (`primary: 5 %`, `secondary: 35 %`) es un punto
aislado y no permite derivar la relación. La primera tarea de la Fase 5 es registrar pares
(Δ% ventana de 5 h, Δ% semanal) para estimar el ratio con intervalo de confianza en ambos
proveedores.

### 8.1 El motor de caducidades: el problema que de verdad hay que resolver

Este es el requisito central del usuario, expresado con sus palabras: *"no desaprovechar
cuota"*, *"ayer tenía un reset de Codex para el día 30 y uno para el día 1 y no los
aproveché"*, *"cuál es el punto más límite para activar un reinicio para que dé tiempo a
usarlo del todo"*, *"no puedes usar cuatro ventanas en un día, que eso son veinte horas"*.

Combinando los hallazgos de la sección 2.4, el problema queda definido con precisión:

**Un reinicio extraordinario no se canjea, se *consume en dos fases*.** La secuencia
obligada es:

```
gastar la cuota  →  canjear el reinicio  →  volver a gastar la cuota fresca
      fase A              instante              fase B
```

- La **fase A** es necesaria porque un reinicio no es aplicable sobre una cuota vacía
  (`applicable_available_count: 0` con ambas ventanas al 0 %).
- La **fase B** es necesaria porque si no, se canjea un reinicio para no usarlo: la
  capacidad liberada se pierde igual.
- **Las dos fases tienen que caber antes de la caducidad del reinicio.**

Por eso un reinicio se pierde aunque uno se acuerde de él: se pierde por no haber empezado
la fase A con suficiente antelación.

**La restricción dura es el tiempo de reloj, no la cuota.** Agotar un presupuesto semanal
requiere del orden de 6 ventanas completas de 5 horas. Las ventanas de 5 horas son
secuenciales: una no empieza hasta que la anterior se reinicia. Por tanto **6 ventanas
necesitan como mínimo 30 horas de reloj**, y en la práctica más, porque hay que estar
delante. El usuario lo expresa directamente: cuatro ventanas en un día son veinte horas,
y eso no ocurre.

De ahí sale el cálculo que el motor debe hacer, y que ningún proyecto existente hace:

```
ventanas_necesarias   = presupuesto_restante / puntos_por_ventana
horas_de_reloj_minimas = ventanas_necesarias × 5 h
dias_necesarios        = ventanas_necesarias / ventanas_por_dia_realistas(disponibilidad)

ultimo_canje_util  = caducidad_reinicio − tiempo_fase_B
ultimo_arranque_A  = ultimo_canje_util  − tiempo_fase_A − margen
```

donde `ventanas_por_dia_realistas` sale de la disponibilidad personal del usuario (Fase 3),
no de dividir 24 entre 5. Si `ultimo_arranque_A` ya ha pasado, el reinicio **no es
salvable** y el sistema debe decirlo en lugar de sugerir un plan imposible.

**Aviso, no automatismo.** El sistema avisa con antelación configurable (el usuario pide
tres días) con un mensaje accionable del tipo *"tienes un reinicio que caduca el día 12;
para aprovecharlo tienes que empezar a gastar la cuota semanal el día 7"*. El canje lo hace
el usuario. Esto es coherente con el principio de no canjear sin autorización, y con la
advertencia de `quota-burn-for-t3` de que la ruta de canje de ninguno de los dos
proveedores está validada.

**Caso real del usuario, calculado con los datos en vivo del 2026-12-02 18:24 local:**

| Dato | Valor |
|---|---|
| Ventana de 5 h | 0 % usado, **sin iniciar** |
| Ventana semanal | 0 % usado, **sin iniciar** |
| Reinicios disponibles | 2, ambos "Full reset (Weekly + 5 hr)" |
| Caducidad del primero | 2026-12-12 21:10 local — **10 días** |
| Caducidad del segundo | 2026-12-26 05:53 local — 23 días |

Con la hipótesis de 16 puntos por ventana, agotar el presupuesto semanal son ~6,25 ventanas
≈ 31 h de reloj como mínimo. En 10 días hay margen de sobra para una fase A y una fase B,
pero **solo si la fase A empieza pronto**: la semana natural que arranque hoy se reinicia
sola a los 7 días, así que la secuencia útil es agotar la semana en curso, dejar que se
reinicie o canjear, y agotar la siguiente antes del día 12. Los dos reinicios **no se
pueden aprovechar en la misma semana**: cada uno necesita su propia fase de gasto previo.

Este caso es el primer test de aceptación del motor de la Fase 2.

**Segundo caso real, y este es urgente. Claude, mismo instante (2026-12-02 18:34 local):**

| Ventana | Usado | Restante | Reinicio |
|---|---|---|---|
| 5 h | 21 % | 79 % | 2026-12-02 22:50 local, en 4,3 h |
| Semanal | 30 % | **70 %** | 2026-12-03 04:00 local, **en 9,4 h** |

Setenta puntos de presupuesto semanal se evaporan en 9 horas y media. Con la semilla de 13
puntos por ventana, recuperar 70 puntos exigiría ~5,4 ventanas completas, o sea unas 27
horas de reloj. En 9,4 horas caben 1,9 ventanas: **se pueden rescatar ~25 puntos y se
pierden ~45 irremediablemente.**

Es exactamente el escenario que el usuario describe —*"la voy a perder porque se va a
resetear"*— y demuestra tres cosas:

1. El aviso de tres días es imprescindible: a 9 horas del reinicio ya no hay plan posible,
   solo daños limitados.
2. El motor tiene que reportar **cuánto es rescatable y cuánto no**, no solo el total
   restante. Un "te quedan 70 puntos" aquí es engañoso.
3. Un reinicio extraordinario de Claude, si lo hubiera, tampoco serviría de nada en esta
   situación: no hay tiempo para la fase B.

Segundo test de aceptación del motor.

### 8.2 La caducidad útil no es la caducidad declarada

Regla derivada de los datos reales, y no la hace ninguna herramienta existente:

```
caducidad_util = min(caducidad_del_reinicio, proximo_reinicio_natural)
```

Después de un reinicio natural la cuota vuelve a 100 % por sí sola, así que un reinicio
extraordinario canjeado más tarde no aporta nada. Su valor **se desploma a cero en el
reinicio natural**, no en la fecha que anuncia el proveedor.

Aplicado a los datos del 2026-12-02:

| Reinicio | Caducidad declarada | Reinicio natural | **Caducidad útil** |
|---|---|---|---|
| Claude `full-reset-2611` | 2026-12-10 23:00 | 2026-12-10 04:00 | **2026-12-10 04:00** |
| Codex, concedido 12-nov | 2026-12-12 21:10 | 2026-12-09 18:40¹ | **2026-12-09 18:40** |
| Codex, concedido 26-nov | 2026-12-26 05:53 | depende del ciclo | por calcular |

¹ Solo si la ventana semanal arranca hoy; está sin iniciar, así que esta fecha se mueve con
el primer uso.

El reinicio de Codex tiene por tanto **3 días menos de vida útil** que los que anuncia, y
el de Claude 19 horas menos.

**Y el momento de canje óptimo**: en cuanto la utilización sea máxima, no más tarde. Si se
llega al 100 % tres días antes del límite, canjear ya; la ganancia neta ya es máxima y
canjear antes adelanta el ciclo siguiente, lo que da más ciclos al mes. Formulado:

```
canjear cuando  utilizacion ≈ 100 %
y nunca después de  caducidad_util
```

### 8.3 Plan de diciembre con la disponibilidad real del usuario

Disponibilidad declarada: **2 ventanas de 5 horas al día**. Con las semillas de 16 puntos
por ventana en Codex y 13 en Claude:

| | Puntos/día | Días para agotar 100 puntos |
|---|---|---|
| Codex | 32 | **3,1** |
| Claude | 26 | **3,8** |

Dos consecuencias inmediatas:

**1. Un presupuesto semanal se agota en la mitad de la semana.** Quedan ~3,9 días muertos
por ciclo natural en Codex y ~3,2 en Claude. Ese hueco es precisamente lo que un reinicio
extraordinario rellena, y por eso los reinicios valen mucho con esta disponibilidad:
convierten tiempo muerto en capacidad.

**2. La ventana semanal sin iniciar no se pierde, pero cuesta ciclos.** El usuario lo
planteó así: *"si no la uso la tomo por culo"*. Matiz importante: la cuota **no se pierde**
por no empezar, porque el reloj no arranca. Lo que se pierde es **tiempo de calendario**:
cada día de retraso en arrancar es un día menos para meter ciclos en el mes. Con 29 días de
diciembre por delante caben 4 ciclos naturales de Codex (400 puntos) y, con los dos
reinicios, 6 ciclos (600 puntos) que requieren 18,6 días de trabajo. **Los dos reinicios
valen un +50 % de capacidad de Codex este mes**, pero solo si los ciclos no se solapan con
tiempo muerto.

Secuencia que sale del cálculo, con los datos del 2026-12-02 18:40:

**Codex** — ambas ventanas al 0 %, sin iniciar.

1. Empezar **hoy**. Cada día de retraso es capacidad de calendario perdida.
2. Agotar el presupuesto semanal hacia el **6 de diciembre**.
3. Canjear el reinicio del 12-nov al llegar al 100 %. **Límite real: 9 de diciembre**, no
   el 12.
4. Agotar de nuevo hacia el 9-10 de diciembre.
5. Canjear el reinicio del 26-nov cuando se vuelva a llenar. Límite: 26 de diciembre.

**Claude** — 30,4 % consumido, reinicio natural en 9,4 horas.

1. La semana en curso está perdida en su mayoría: de 70 puntos restantes, ~25 son
   rescatables en 9,4 horas y ~45 no.
2. Semana nueva desde el 3 de diciembre a las 04:00. Agotarla hacia el **7 de diciembre**.
3. Canjear `full-reset-2611` al llegar al 100 %. **Límite útil: 10 de diciembre a las
   04:00**, no las 23:00 que declara.

Todas estas cifras dependen de las semillas de 16 y 13 puntos, que son **estimadas**. El
primer trabajo de la Fase 5 es sustituirlas por medidas propias.

### 8.4 Antelación de los avisos: tres días no basta

Con la disponibilidad real, aprovechar un reinicio exige dos fases de gasto:

| | Fase A | Fase B | **Antelación mínima** |
|---|---|---|---|
| Codex | 3,1 días | 3,1 días | **6,2 días** |
| Claude | 3,8 días | 3,8 días | **7,7 días** |

Un aviso a tres días llega cuando ya es imposible encadenar las dos fases. Recomendación:

- **Aviso principal calculado**, disparado en `ultimo_arranque_A`, con el mensaje que pidió
  el usuario: *"tienes un reinicio con caducidad útil el día 9; para aprovecharlo tienes
  que empezar a gastar la cuota semanal el día 3"*. Es el único aviso que se adapta a la
  disponibilidad y al presupuesto reales.
- **Recordatorios fijos** a **8 días**, **4 días** y **24 horas** de la caducidad útil,
  como red de seguridad por si el cálculo falla o la disponibilidad cambia.
- Un aviso adicional cuando un reinicio pasa a **no salvable**, para cerrarlo y no seguir
  recordándolo.


> **Corrección pendiente de verificar (2026-12-02).** El cálculo anterior supone que la fase B
> también tiene que caber antes de la caducidad útil. Probablemente no es así: en Codex la
> semana se ancla al primer uso y el reinicio es "Full reset (Weekly + 5 hr)", así que canjear
> arrancaría **una semana nueva de 7 días** y la fase B dispondría de ella entera. Si se
> confirma, la restricción solo afecta a la fase A: llegar al 100 % y canjear antes del
> reinicio natural. La antelación necesaria bajaría a unos **3,1 días en Codex y 3,8 en
> Claude**, que es lo que propuso el usuario. Y el valor de un reinicio pasaría a medirse en
> **días muertos evitados**, no en puntos devueltos. Se confirma con el primer canje real
> observando `reset_at` justo después. Hasta entonces el motor usa el cálculo conservador
> y lo etiqueta como tal.

### 8.5 Primera observación real del ratio de Codex

Al ejecutar `aisched status` por primera vez contra la cuenta real (2026-12-02 ~19:45), la
semana de Codex **ya estaba iniciada** por el propio trabajo de implementación de la Fase 1,
delegado en Codex: unos 27 minutos de trabajo y unas 3.100 líneas de Go.

| Ventana | Antes | Después |
|---|---|---|
| 5 h | 0 %, sin iniciar | **21 %** |
| Semanal | 0 %, sin iniciar | **3 %** |

Ratio implícito: 3 / 21 × 100 = **~14,3 puntos semanales por ventana completa**. Con el
redondeo a enteros del endpoint (semanal 2,5–3,5; sesión 20,5–21,5) el intervalo es
**11,6–17,1**. La semilla de 16 cae dentro.

Es **una sola observación con intervalo amplio**, no una calibración. Pero es la primera
cifra propia, y confirma el orden de magnitud de la semilla heredada.

Corolario sobre el reinicio de Codex: la semana arrancó a las 18:44 y reinicia el
**2026-12-09 18:44**. La caducidad útil del reinicio del 12-nov queda por tanto en esa fecha,
como se había calculado en §8.2.

---

## 9. Arquitectura mínima viable propuesta

Sin interfaz gráfica, motor primero, cinco capas separadas.

```
                 ┌──────────────────────────────────────────────┐
                 │  cmd/aisched     status · collect · budget   │
                 │                  resets · plan               │
                 │  (Fase 6)        servidor MCP + HTTP         │
                 └──────────────────┬───────────────────────────┘
                                    │
                 ┌──────────────────┴───────────────────────────┐
                 │  internal/engine   burnrate · windowsim ·    │
                 │                    expiry · planner          │
                 └──────────────────┬───────────────────────────┘
                                    │
                 ┌──────────────────┴───────────────────────────┐
                 │  internal/store    SQLite: samples, windows, │
                 │                    resets, tasks, calibration│
                 └──────────────────┬───────────────────────────┘
                                    │
   ┌────────────────────────────────┴────────────────────────────────┐
   │  internal/collect                                              │
   │   codex_api.go        → wham/usage + wham/rate-limit-reset-…   │
   │   codex_rollout.go    → ~/.codex/sessions/**/rollout-*.jsonl   │
   │   claude_snapshot.go  → snapshot de claude-hud                 │
   │   claude_api.go       → oauth/usage?cedar_ember=1              │
   └────────────────────────────────────────────────────────────────┘
```

Decisiones técnicas propuestas:

- **Go 1.23+**. El usuario lo prefiere y encaja mejor que Python para esta forma:
  un binario estático sin dependencias de ejecución, apto para cron y para un *daemon*
  ligero, con un cliente HTTP y un parser JSON en la biblioteca estándar. El argumento que
  había a favor de Python — ser el lenguaje de los precedentes algorítmicos — se cae: de
  `claude-quota-planner` se reutilizan unas 30 líneas de aritmética, y de
  `quota-burn-for-t3` (que es JavaScript) solo el bucle de decisión descrito en prosa.
  Para la Fase 6 existe `mark3labs/mcp-go`.
- **SQLite** como única persistencia (`modernc.org/sqlite`, sin CGO). Un fichero, sin
  servidor, consultable desde fuera, suficiente para unos miles de registros al mes.
- Modelo normalizado con `source` y `captured_at` obligatorios en toda muestra y un
  `Confidence` explícito: `confirmed | estimated | unknown`.
- **Sin GUI.** Motor funcional antes que interfaz.
- **Ninguna acción de escritura sobre los proveedores.** El sistema no canjea reinicios,
  no activa gasto adicional y no lanza agentes. Solo lee, almacena, planifica y recomienda.

Entregables del MVP (Fase 1 + el motor de caducidades de la Fase 2):

1. `aisched status` — estado real de ambos proveedores: ventanas de 5 h y semanal, % usado,
   **si la ventana está iniciada o no**, próximo reinicio, inventario de reinicios
   extraordinarios con sus caducidades, y la fuente y antigüedad de cada dato.
2. `aisched collect` — una muestra de cada colector disponible a la base de datos,
   idempotente, apto para cron.
3. `aisched budget` — presupuesto semanal restante, ritmo actual y capacidad que se perderá
   en el próximo reinicio si no se usa.
4. `aisched resets` — por cada reinicio extraordinario: caducidad, si es aplicable ahora,
   **último momento útil para canjearlo**, **último momento para empezar a gastar la fase
   previa**, y si ya no es salvable.
5. Tests de escenarios de consumo y reinicio con relojes congelados y fixtures reales,
   incluido el caso del usuario de la sección 8.1.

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

## 11. Decisiones resueltas y preguntas abiertas

Resueltas el 2026-12-02:

| Punto | Resolución |
|---|---|
| Documento de partida | No existe y no se aportará. El roadmap de la conversación es la fuente única |
| "Quota Burn for T3" | Identificado: `Nejilu/quota-burn-for-t3` |
| "CQ" | Sin identificar; se cierra como no aplicable |
| Verificación en vivo de los endpoints de Codex | **Autorizada y realizada.** Resultados en la sección 2.1 |
| Snapshot de `claude-hud` | **Activado** en `~/.claude/claude-hud.json` → `/home/usuario/.local/share/aisched/claude-usage.json` |
| Lenguaje | **Go**, por preferencia del usuario y por encaje técnico (sección 9) |
| Repositorio git | Creado, rama `main` |
| Instalación de CodexBar | **No se instala.** La llamada directa aporta más datos (sección 6) |

Abiertas:

1. **Lectura en vivo de la cuota de Claude.** Los reinicios extraordinarios de Claude solo
   están en `GET api.anthropic.com/api/oauth/usage?cedar_ember=1`, y su token vive en el
   Keychain (`Claude Code-credentials`), cuya lectura abre un diálogo del sistema.
   El snapshot de `claude-hud` ya activado da las ventanas de 5 h, semanal y por modelo,
   **pero no los reinicios extraordinarios**. ¿Autorizas la lectura del Keychain para
   completar el inventario de Claude?
2. **Disponibilidad personal.** El motor de caducidades necesita saber cuántas ventanas de
   5 horas puedes realmente atender por día, y en qué franjas. Sin ese dato el cálculo del
   "último momento útil" es una cuenta teórica. ¿Lo defines ahora o lo inferimos de tu
   histórico de sesiones?
3. **Antelación de los avisos.** Has pedido tres días. ¿Fijo tres días como valor por
   omisión, o escalonado (siete días, tres días, un día)?

---

## 12. Referencias

- `steipete/CodexBar` — MIT — https://github.com/steipete/CodexBar
  (`docs/cli.md`, `docs/dashboard-api.md`, `docs/claude.md`, `docs/codex.md`)
- `Nejilu/quota-burn-for-t3` — MIT — https://github.com/Nejilu/quota-burn-for-t3
  (`README.md`, `docs/CONFIGURATION.md`)
- `FlukRocker/claude-quota-planner` — MIT — https://github.com/FlukRocker/claude-quota-planner
- `ceptln/quota-burner` — MIT — https://github.com/ceptln/quota-burner
- `pingdotgg/t3code` — ejecutor que requiere `quota-burn-for-t3`
- Precios de Codex — https://developers.openai.com/codex/pricing/
- Uso de Claude Code con planes Pro/Max —
  https://support.claude.com/en/articles/11145838-use-claude-code-with-your-pro-or-max-plan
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

---

## 13. Aplicaciones de escritorio y Claude (investigado el 2026-12-02)

El usuario había visto que *"ahora se pueden crear aplicaciones de escritorio nativas con
Claude"*. Se refiere a **"Install as app"**, en beta desde el 24-nov-2026 para Claude Desktop
en macOS y Windows.

Fuentes: https://claude.com/resources/articles/install-as-app ·
https://support.claude.com/en/articles/18516354-install-an-artifact-as-an-app ·
https://support.claude.com/en/articles/12138966-release-notes

**No produce un binario nativo.** Es una página alojada por Anthropic que se abre en una
ventana propia de Claude Desktop, con permisos de sistema concedidos por manifiesto
(`full-access`, `overlay`, `shortcuts`, `notifications`, `menu-bar`): ficheros, procesos, PTY,
notificaciones, barra de menús y atajos globales. Pero, cita literal: *"To open an app, you
need to be online and signed in to Claude Desktop."* Además las notificaciones mueren con la
ventana, las notificaciones son solo texto de 300 caracteres, y cada versión publicada vuelve
a pedir los permisos.

Otras cosas que se confunden con "app nativa" y no lo son:

- **Desktop Extensions `.mcpb`**: un zip con un servidor MCP y su manifiesto. Sin interfaz.
  https://www.anthropic.com/engineering/desktop-extensions
- **Directorio de plugins**: conectores, *skills* y plugins, no aplicaciones con interfaz.
  https://claude.com/blog/build-plugins-for-claude
- **"Add to Dock" del navegador**: solo atajos, sin ninguna de las capacidades anteriores.
- **Artifacts sin instalar**: la CSP limita `fetch` al propio origen; no pueden leer disco ni
  llamar a un daemon en `localhost`. https://code.claude.com/docs/en/artifacts

**Conclusión**: Claude puede *construir* una aplicación nativa, pero Anthropic no proporciona
un runtime de aplicaciones nativas. Combinado con el requisito del usuario de no depender de
Claude ni de conexión, la decisión es Tauri v2 (ADR-004). Tauri v2 estable desde el
2-oct-2024, versión vigente 2.12.3 (10-oct-2026),
https://v2.tauri.app/release/tauri/all-versions/.
