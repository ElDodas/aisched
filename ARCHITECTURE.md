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

### ADR-002 — Heurística antes que OR-Tools

El espacio de decisión del MVP es elegir ~6 franjas entre ~34, con dos proveedores. Un
voraz lo resuelve en milisegundos, y el error de las **estimaciones de consumo** es
órdenes de magnitud mayor que el error del **optimizador**: un solver ahora optimizaría con
precisión datos inventados.

OR-Tools se reevalúa en la factoría (la Fase 4 se disolvió el 2026-12-07), cuando haya dependencias entre tareas, cadenas
obligadas Claude→Codex→Claude, reserva de capacidad para revisiones y varios proyectos con
prioridades. Eso sí es *scheduling* con precedencias y recursos acumulables, terreno
natural de CP-SAT.

### ADR-003 — Go como lenguaje

**Decisión**: Go 1.26+ (subido desde 1.23 porque `golang.org/x/text` v0.44 lo exige).

Preferencia del usuario, y encaja con la forma del proyecto: un binario estático sin
dependencias de ejecución, apto para cron y para un *daemon* ligero, con cliente HTTP y
JSON en la biblioteca estándar. El argumento que había a favor de Python —ser el lenguaje
de los precedentes algorítmicos— se cae al mirar qué se reutiliza de verdad: unas 30 líneas
de aritmética de `claude-quota-planner`, y de `quota-burn-for-t3` (JavaScript) solo un bucle
de decisión descrito en prosa. Para el servidor MCP de la Fase 6 existe `mark3labs/mcp-go`.

---

### ADR-004 — Interfaz: aplicación de escritorio con Tauri v2, sin depender de Claude

> **Sustituido por ADR-005** en lo relativo a Tauri. Siguen vigentes el requisito
> vinculante (sin Claude ni internet) y las notificaciones en el daemon.

**Decisión**: la interfaz es una web (HTML, CSS y JavaScript) empaquetada como aplicación de
macOS con **Tauri v2**. El binario de Go `aisched` va dentro de la aplicación como
*sidecar*: un programa auxiliar que la interfaz invoca. Go calcula, la web dibuja.

**Requisito vinculante del usuario**: la aplicación **no depende de Claude, de artifacts ni de
conexión a internet** para arrancar. Una herramienta que vigila la cuota de IA no puede
necesitar la cuenta de IA para abrirse.

Alternativas evaluadas el 2026-12-02 (informe completo en `RESEARCH.md` §13):

- *"Install as app" de Claude Desktop* — descartada. Beta desde el 24-nov-2026. Concede
  ficheros, procesos, notificaciones y barra de menús, pero no produce un binario: es una
  página alojada por Anthropic que exige estar *"online and signed in to Claude Desktop"*.
  Incumple el requisito vinculante.
- *Desktop Extensions `.mcpb`* — descartadas: son servidores MCP sin interfaz.
- *SwiftUI* — descartado: no hay componente de calendario de eventos para macOS, la rejilla
  habría que construirla a mano, y obliga a un segundo lenguaje con IPC manual hacia Go.
- *Electron* — descartado: unos 150 MB y el mantenimiento más alto.
- *Web local servida por el daemon* — válida como paso intermedio, porque es el mismo código
  que irá dentro de Tauri. No como destino: sin presencia en la barra de menús.
- **Tauri v2** — adoptada. `.app` real, offline, unos 10 MB, usa el motor web del sistema.
  `externalBin` empaqueta el binario de Go tal cual. Calendario libre en el webview.
  Uso personal sin distribución: se puede prescindir de firma y notarización.

**Las notificaciones viven en el daemon Go bajo `launchd`, no en la interfaz.** Un aviso de
reinicio solo sirve si dispara con la aplicación cerrada, que es cuando importa.

---

### ADR-005 — Envoltorio nativo en Swift en lugar de Tauri

**Fecha**: 2026-12-02. **Sustituye** a ADR-004 en la elección de Tauri.

**Decisión**: la aplicación de escritorio es un `.app` mínimo en Swift (AppKit + WebKit,
`desktop/macos/main.swift`, unas 200 líneas) que:

- pone un icono en la barra de menús con la instrucción de cada cuenta; el icono cambia
  cuando hay algo urgente;
- abre una ventana propia con la misma web local (`WKWebView` sobre `127.0.0.1:8742`);
- si el agente `serve` de `launchd` no responde, arranca `aisched serve` como proceso hijo.

**Motivo**: Tauri exige instalar Rust (unos 1,5 GB de descarga y 3 GB tras compilar). El
compilador de Swift ya está en las Command Line Tools del equipo, así que no se instala
nada y el `.app` pesa menos de 200 KB. El objeción que ADR-004 ponía a SwiftUI (construir el
calendario a mano y un segundo lenguaje con IPC hacia Go) no aplica: la app no dibuja
nada propio ni habla con Go por IPC; muestra la web existente y lee `/api/plan` por HTTP.

**Coste aceptado**: solo macOS. El usuario no usa otros sistemas. Si algún día hiciera
falta, la web sigue siendo el mismo código y Tauri se puede retomar sin tocar el motor.

**Firma**: ad hoc (`codesign --sign -`), suficiente para uso personal sin distribución.

### ADR-006 — Retención del histórico por archivado, no por borrado

**Fecha**: 2026-12-07. **Decidido por el usuario** entre las dos opciones planteadas.

**Problema**: la base crece unos 8,1 MB cada 3 días, con unas 730 muestras diarias y ~1,2 MB
de payload al día. Son **~1 GB al año**, y la regla de datos del proyecto dice que el
histórico es append-only: no se borra y no se sobreescribe. Así que solo puede crecer. La
mayoría de esas muestras son redundantes: capturas consecutivas en las que no cambió nada.

**Decisión**: archivado por resolución decreciente.

- Las muestras de los últimos **30 días** se conservan íntegras. Es el rango que usan el
  motor de ritmo, el detector de canjes y la calibración.
- Pasados 30 días se conserva **una muestra por hora**, más, obligatoriamente y sin excepción:
  toda muestra en la que cambie el porcentaje de una ventana, toda transición de ventana
  iniciada a no iniciada o al revés, toda muestra en la que cambie el inventario de reinicios,
  y los extremos de cada ventana.
- El resto **se mueve** a una base de archivo aparte (`history-archive.db`). No se borra. La
  base principal queda con la resolución reducida y el archivo conserva el original.
- El archivado es un comando explícito, nunca automático al arrancar. Deja constancia de qué
  rango movió y cuántas muestras, y es idempotente.

**Por qué no la alternativa**: bajar la frecuencia de muestreo cuando nadie mira la web genera
menos datos y no necesita limpieza, pero sacrifica resolución **en el presente**, que es justo
lo que necesita la calibración del ratio por cuenta (`F2-5`) y la Fase 5. Hoy la debilidad
principal del proyecto es que planifica sobre semillas heredadas; reducir la señal con la que
se van a calibrar empeora eso para ahorrar disco, que es el recurso más barato de los dos.

**Compatibilidad con la regla append-only**: la regla existe para que una medición no se
reescriba nunca y las correcciones sean muestras posteriores. Mover una muestra a otra base no
la reescribe ni la contradice. Los triggers que bloquean `UPDATE` y `DELETE` en
`internal/store/store.go` **no se relajan**: el archivado necesita su propia ruta explícita,
auditada, y no una excepción general a los triggers.

**Coste aceptado**: una consulta que necesite resolución fina de hace más de 30 días tiene que
abrir el archivo. Es un caso raro y vale la pena.

**Implementación** (`C-8`): `aisched archive` copia los registros seleccionados al
archivo adjunto y reconstruye las tres tablas de histórico de la base principal,
con sus índices y triggers, en una transacción. SQLite requiere desactivar las claves
foráneas de la conexión de archivado antes de iniciar la transacción. Antes del
`COMMIT`, `foreign_key_check` comprueba las dos bases. El diario de rollback permite
confirmarlas de forma atómica.

**Consecuencia que hay que tener presente: el archivado exige que la base no esté en WAL.**
Confirmar de forma atómica dos ficheros adjuntos necesita el *superjournal* de SQLite, que no
existe en modo WAL. Por eso `aisched archive` **comprueba el diario antes de mover nada** y se
niega con un error explícito si la base no tiene diario de rollback en disco con
`synchronous=FULL`. Negarse es lo correcto: la alternativa sería un movimiento a medias capaz de
dejar muestras en ninguna de las dos bases. Hoy la base está en modo `delete` con
`synchronous=FULL` y funciona; si alguien activa WAL por rendimiento, el archivado deja de
funcionar hasta que se revierta. Verificado en vivo el 2026-12-09: con una copia en WAL, el
comando sale con error y no mueve ninguna fila.

### ADR-007 — El doble del contrato es el servidor real, no una reimplementación

**Fecha**: 2026-12-09. Decisión técnica de Claude, delegada por el usuario.

**Problema**: la factoría necesita probar su cliente de `aisched` sin el servicio vivo (`S-7`,
petición `P-4` de su investigación `R-4`). Lo habitual es un doble en memoria que imite el
contrato. Pero aquí el contrato **no es solo forma**: `fit` combina la ventana semanal, la de
sesión, la política mixta, la reserva semanal y el intervalo de los puntos por ventana; las
reservas descuentan margen dentro de una transacción; el consumo es idempotente por pareja de
cuenta y clave, y cierra su reserva de forma atómica. Un doble escrito a mano duplica todo eso y
**se desvía en silencio**: la factoría pasaría sus pruebas contra un `aisched` que no existe.

**Decisión**: el doble es el **mismo código** que sirve `aisched serve`, montado sobre un estado
de prueba.

- La capa HTTP de `/v1` y lo que necesita (`planServer`, `accountPlan`, `windowPoints`) sale de
  `package main` a un paquete interno importable, `internal/server`. `cmd/aisched` lo usa igual
  que hoy.
- Un paquete público, `api/v1/v1test`, monta ese servidor sobre una base SQLite temporal, un
  reloj controlable y un estado declarado por la prueba, **sin colectores**: ni red, ni
  Llavero, ni ficheros del usuario. Go permite que la factoría importe `v1test` aunque este
  importe paquetes `internal/` del mismo módulo.
- El estado se declara en tipos públicos y pasa por el **mismo** camino puro que construye el
  plan en producción, motor incluido. `/v1/risk` sale del motor real, no de una cifra puesta a
  mano.

**Por qué no la alternativa** (doble reimplementado con fixtures doradas, que es lo que proponía
`P-4`): las fixtures fijan la forma del JSON en los escenarios que alguien escribió, no la
semántica en los que no escribió. Con el servidor real, la desviación no es improbable: es
imposible, porque no hay segunda implementación.

**Coste aceptado**: una refactorización sin cambio de comportamiento en `cmd/aisched`, y la
factoría arrastra en sus pruebas las dependencias de `aisched`. Son las mismas que ya usa
(`modernc.org/sqlite` v1.34.5); `golang.org/x/sys` sube de versión.

**Lo que no cubre**: que el servicio **desplegado** sea el de `HEAD`. Eso es despliegue, no
contrato: la factoría lo comprueba con una prueba en vivo opcional y de solo lectura, nunca con
escrituras, porque una reserva o un consumo de prueba quedarían para siempre en una base
append-only.

---

### ADR-008 — La guarda monotónica cede ante la evidencia del inventario, y descarta por ventana

**Fecha**: 2026-12-12. Decisión técnica de Claude, delegada por el usuario.

**Problema**: `Monitor.Record` (`internal/engine/monitor.go`) descarta la muestra cuando una
ventana baja más de un punto dentro de la misma ancla de `resets_at`. La guarda supone que el
consumo de una ventana nunca decrece mientras el ancla no cambie. Para la semanal de Claude ese
supuesto es **falso por construcción**: su ancla es un calendario fijo y un canje pone el consumo
a cero sin moverla (`RESEARCH.md` §2.8).

El coste real, no hipotético: el canje de `personal-claude` del 2026-12-10 a las 20:40 UTC dejó la
cuota publicada congelada en la lectura anterior, **1,5 días y contando**, y lo habría seguido
estando hasta el 17-dic a las 03:00. Toda muestra posterior, de `claude-api` y de `claude-hud`,
llevaba el mismo motivo de descarte. La web, la app y `/v1/capacity` servían sesión al 100 % con
un `resets_at` ya vencido mientras la cuota real estaba al 4 %. El plan del día se construyó sobre
eso. Y al ser un replay del histórico, reiniciar nada lo arreglaba.

**Decisión**: la bajada se acepta cuando hay **evidencia dura de canje**, y el descarte pasa a ser
por ventana, no por muestra.

1. **Evidencia dura**: el inventario de reinicios de la misma cuenta y la misma fuente baja
   exactamente en 1 entre la lectura anterior y la de la caída. Es la misma señal que ya usa
   `DetectRedemptions` para delimitar el intervalo de un canje (`decreases`), y la misma que
   descartó el falso canje de §2.6, donde el inventario no cambió.
2. **Sigue haciendo falta una lectura de confirmación** antes de publicar: ancla compatible y consumo
   no decreciente, como en el camino de doble confirmación que ya existe. La evidencia del
   inventario autoriza la caída; no sustituye la confirmación.
3. **Descarte por ventana**: una ventana sospechosa conserva su valor anterior y las demás
   ventanas de la muestra se publican. Hoy una semanal sospechosa tira también la ventana de 5 h,
   que en el caso real era correcta. Es el comportamiento que ya tiene el camino `suspicious`.
4. **El umbral del 90 % de `DetectRedemptions` deja de ser condición necesaria.** El canje real se
   hizo con la semanal al 52,4 %, porque el crédito caducaba esa noche a las 22:00. Con el
   inventario como evidencia, el umbral no añade protección y oculta canjes reales, que es
   precisamente el evento que este proyecto existe para medir.

**Por qué no las alternativas:**

- *Quitar la guarda o degradarla a aviso*: protege de datos corruptos y de la mezcla de fuentes
  (`claude-hud` redondea a entero, la API da décimas, de ahí la tolerancia de un punto). Sin ella
  una lectura mala reescribe el histórico de consumo y la calibración.
- *Usar el camino de doble confirmación que ya existe*: no alcanza. `recordEarlyReset`
  (`internal/engine/early_reset.go`) veta el evento cuando el ancla nueva no se ha movido, y exige
  **inventario sin cambios**. Las dos condiciones son correctas para un reinicio anticipado del
  proveedor (§2.6) y son justo lo contrario de un canje. Son eventos distintos y necesitan
  criterios distintos.
- *Esperar al cambio de ancla*: es lo que hace hoy. Significa hasta siete días de cuota ciega
  después de cada canje.

**Riesgo asumido**: si una fuente diera un dato corrupto dentro del mismo intervalo en que el
inventario baja en 1, se aceptaría. Mitigación: la lectura de confirmación sigue siendo
obligatoria, y el intervalo del inventario es de minutos.

**Lo que no cambia**: el reinicio anticipado del proveedor (§2.6, inventario sin cambios) sigue
tratándose con el camino de `early_reset` y su doble confirmación. La guarda sigue descartando
cualquier otra bajada dentro de la misma ancla.

---

### ADR-009 — Una fuente de más rango puede corregir a la baja lo que dejó una de menos

**Fecha**: 2026-12-13. Decisión técnica de Claude, delegada por el usuario.

**Problema**: la guarda monotónica de `Monitor.Record` compara cada lectura con el máximo anclado
en la ventana, **sin importar qué fuente lo dejó**. Cuando `claude-api` no está disponible, la
semanal de `claude-hud` puede subir por lecturas que no son una serie (`RESEARCH.md` §2.9), y ese
valor se queda como referencia de la semana. Cuando `claude-api` vuelve, su lectura medida queda
por debajo y la guarda la descarta. La API, que es la única fuente de Claude ordenable en el
tiempo, queda vetada por una fuente que no lo es hasta que cambie el ancla.

El caso real, `personal-claude`, 2026-12-13, con `C-28` aplicada: `claude-hud` dejó la semanal en el
26 % el 11-dic a las 17:22 UTC. Las credenciales de la API volvieron el 13-dic y cada lectura
(3,9 %, 4,1 %, 4,3 %, 4,5 %) se descarta con `usage decreased in the same window (weekly/all: 26%
to 4.5%)`. Sin esta decisión, la semanal sigue publicada en el 26 % hasta el 17-dic a las 03:00 UTC.

**Decisión**: el valor anclado recuerda qué fuente lo dejó, y la bajada se acepta cuando la lectura
viene de una fuente de **más rango** que esa, con lectura de confirmación.

1. **Rango**: el mismo de `collect.CalibrationRank` (`claude-api` 2 > `claude-hud` 1, `codex-api`
   2 > `codex-rollout` 1). Una sola tabla de rangos en el código para las dos decisiones.
2. **Solo de más a menos**: una lectura de rango igual o menor que la que dejó el ancla sigue
   pasando por la guarda como hoy. Una bajada de `claude-hud` bajo un valor de `claude-api` se
   sigue descartando por ventana; eso es justo lo que protege la guarda.
3. **Con confirmación**: igual que en `ADR-008`, hace falta una segunda lectura de la misma fuente
   de más rango, con ancla compatible y consumo no decreciente, antes de publicar. Una única
   lectura de la API no reescribe la semana.
4. **Al confirmar, el ancla pasa a ser de la fuente de más rango**: desde ahí, el resto de lecturas
   de menos rango se comparan contra el valor de la API.

**Por qué no las alternativas:**

- *Guarda por fuente* (cada fuente comparada solo consigo misma): deja que la publicación oscile
  entre fuentes, cada una monotónica por su lado, y reabre la mezcla de enteros y décimas que la
  tolerancia de un punto cubre.
- *Que `claude-hud` nunca fije el ancla*: con la API caída no habría guarda sobre la semanal de
  `claude-hud`, que es cuando más falta hace.
- *Esperar al cambio de ancla*: hasta siete días de cuota falsa con la fuente buena funcionando.

**Riesgo asumido**: una lectura corrupta de la fuente de más rango, repetida en dos ciclos, se
acepta. Es el mismo riesgo que ya se asume con esa fuente fuera de esta situación, porque la API
de Claude es la única ordenable.

**Lo que no cambia**: `ADR-008` (bajada autorizada por el inventario), el camino de reinicio
anticipado de `early_reset` y la representación de la semanal de `claude-hud` como dato retenido
con la API caída, que es `C-29`.

---

### ADR-010 — Una instantánea de `claude-hud` sin ventana de 5 h viva no mueve la cuota

**Fecha**: 2026-12-13. Decisión técnica de Claude, delegada por el usuario.

**Problema**: el fichero de `claude-hud` es la última escritura de cualquier sesión, y una sesión
parada repite los `rate_limits` de su última respuesta cada 5 s (`RESEARCH.md` §2.9, CONFIRMADO).
Dentro de una ancla sin canje, el máximo entre sesiones es el valor más reciente y la guarda
monotónica acierta. Tras un canje de Claude, que no mueve el ancla semanal, las sesiones paradas
envían valores previos al canje, más altos que el real, y la guarda retiene un dato falso. Con la
API caída no hay nada que lo corrija (`ADR-009` necesita la API).

**Decisión**:

1. **Instantánea vieja.** Una lectura de `claude-hud` cuya ventana de 5 h falta, o trae el
   reinicio en o antes de `updated_at`, se trata como procedente de una sesión parada. Su semanal
   se guarda en el histórico, con su motivo, pero **no se publica ni mueve el ancla**, ni hacia
   arriba ni hacia abajo. Se publica el valor anterior, marcado como retenido.
2. **Instantánea viva.** La que trae ventana de 5 h viva sigue el camino de hoy, guarda incluida.
3. **Procedencia honesta.** Toda ventana publicada desde `claude-hud` sale con confianza
   `estimated`, no `confirmed`, en `/v1` y en `/api/plan`: el valor es una medición, pero la fuente
   no se puede ordenar en el tiempo. La confianza pasa a ser **por ventana**, porque desde
   `ADR-008` una muestra publicada mezcla ventanas de fuentes distintas.
4. **Aviso visible.** Cuando la semanal publicada viene de `claude-hud`, o está retenida por el
   punto 1, `status` y la web lo dicen y explican por qué. Si en esa misma ancla hubo un canje
   confirmado, el aviso añade que el valor puede ser anterior al canje.

**Por qué no las alternativas:**

- *Confianza `unknown` para toda semanal de `claude-hud`*: por la regla 5 del contrato, la factoría
  dejaría de despachar en la cuenta cada vez que la API cae, también en el caso común sin canje,
  en el que el dato es bueno.
- *Descartar `claude-hud` entero*: con la API caída la cuenta se quedaría sin cuota visible, y
  `RESEARCH.md` §2.9 muestra que las instantáneas con ventana viva concuerdan con la API en el
  90 % de los casos.
- *Esperar a que `claude-hud` escriba la hora de la última respuesta*: es una mejora en un
  proyecto de terceros. Se puede pedir, pero no se puede dar por hecha.

**Confianza de la señal**: PROBABLE, no confirmada. Separa las dos poblaciones en el histórico (93 %
frente a 10 % de discrepancias con la API), pero no se ha visto el mecanismo. El riesgo de que la
señal falle es acotado: una instantánea viva pero vieja sigue pasando por la guarda como hoy, y
una instantánea sin ventana pero buena solo retiene un valor que la siguiente sesión activa, o la
API, ponen al día.

**Lo que no cambia**: `ADR-008`, `ADR-009` y el resto de fuentes. Los valores de confianza del
contrato son los mismos tres; lo que cambia es cuál recibe una ventana de `claude-hud`.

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
│                     Planner: Greedy (MVP) | CpSat (futuro)   │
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
| Claude | `oauth/usage?cedar_ember=1` — precisión decimal y **única vía para los reinicios extraordinarios** | snapshot de `claude-hud` — sin red, **solo como respaldo** (ver invariante 4) | CLI PTY (`claude /status`) |

Credenciales: Codex lee el token OAuth de `~/.codex/auth.json`; Claude lo lee del Keychain
(`Claude Code-credentials`). Cabeceras de Codex confirmadas: `Authorization: Bearer`,
`chatgpt-account-id`, `User-Agent: codex_cli_rs/<versión>`. Claude requiere además
`anthropic-beta: oauth-2025-04-20` y un token con *scope* `user:profile`.

Los endpoints de prioridad 1 de Codex y Claude son internos y no documentados por los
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

Las reservas de capacidad de [S-4](TASKS.md#s-4--reservas-de-capacidad--hecha--codex)
siguen ese invariante en `reservation_events` desde la versión 4 de SQLite. La
decisión de ajuste y el evento `held` comparten una transacción `BEGIN IMMEDIATE`.
Un evento posterior cierra la reserva, y su caducidad se deriva del reloj. Las
consultas descuentan los puntos vigentes por `account_id`.

**Invariante 2 — una ventana con `UsedPercent == 0` y `reset_after == duración completa`
no ha empezado, y su `ResetsAt` no es una fecha real.** Confirmado en vivo: con todo a cero,
Codex devuelve `reset_after_seconds` igual a la duración íntegra de la ventana, es decir
"ahora + duración". Persistir eso como fecha de reinicio produciría un calendario
inventado. El reloj de la ventana arranca con la primera petición, no con el calendario.

**Invariante 3 — un dato ausente no es un cero.** Si el proveedor no reporta una ventana,
la ventana está ausente.

**Invariante 4 — dentro de una misma ventana, el consumo no baja.** Si dos muestras
comparten ventana (mismo `resets_at`), la más reciente no puede tener menos `UsedPercent`
que la anterior. Una muestra que lo incumpla es **obsoleta aunque su `captured_at` sea
nuevo**, y se descarta con el motivo registrado.

La comparación usa el cupo del plan. Un cambio explícito de plan inicia una nueva
referencia de consumo para el mismo `resets_at` (escenario 9 de F1-8).

Motivo, observado el 2026-12-02: el snapshot de `claude-hud` lo escriben **todas** las
sesiones abiertas de Claude Code, cada 5 segundos y sobre el mismo fichero. Claude Code solo
actualiza la cuota de una sesión cuando esa sesión hace una petición, de modo que una sesión
abierta hace una semana sigue enviando los porcentajes de hace una semana. Gana la última que
escribe. Con cuatro sesiones abiertas el fichero mostraba semanal 27 % y ventana de 5 h
nula, mientras la API daba 35,5 % y 62,4 %. Un `captured_at` reciente no garantiza un dato
reciente.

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
añade sin tocar nada más cuando entren restricciones con precedencias (hoy fuera de alcance). En Go, CP-SAT se
usaría vía el binario de OR-Tools o un servicio aparte, lo que refuerza mantener la
decisión detrás de esta interfaz.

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
| Lenguaje | Go 1.26+ | ADR-003: binario estático, cron y *daemon* sin dependencias de ejecución |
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

---

## 10. Cuentas

`Account` es la entidad de primer nivel. Un proveedor no tiene una cuota: tiene N cuentas,
cada una con sus ventanas, su inventario de reinicios y su política.

```go
type Account struct {
    ID        string        // "personal-claude" | "personal-codex" | "cliente-1"
    Provider  Provider
    Plan      string        // pro | plus | team
    Owner     string        // "self" | "cliente:1"
    Policy    AccountPolicy // maximize | mixed
    ConfigDir string        // CLAUDE_CONFIG_DIR o CODEX_HOME; vacío = por omisión
    Snapshot  string        // fichero de claude-hud de esta cuenta
    Projects  []string
}
```

### Separación de credenciales

Verificada en los binarios instalados, sin herramientas de terceros:

- **Claude**: `CLAUDE_CONFIG_DIR` cambia el nombre del servicio del Keychain a
  `Claude Code-credentials-<8 hex del sha256 del directorio en NFC>`. Sin la variable, sin
  sufijo. Dos cuentas conviven sin colisión. Detalle en `RESEARCH.md` §2.5.
- **Codex**: `CODEX_HOME`, un directorio por cuenta con su `auth.json`.

El colector lee todas las cuentas sin cambiar de contexto: calcula el servicio de cada una y
consulta la entrada correspondiente. No intercambia credenciales ni refresca tokens.

### Políticas

- **`maximize`** — cuentas propias. Gastar el 100 %, encadenar ciclos, aprovechar reinicios.
- **`mixed`** — cuenta del cliente. Dos bolsas: **reservada** para el trabajo del cliente e
  intocable para lo propio, y **excedente** por encima. El excedente se libera cuando la
  ventana semanal está a punto de reiniciar **y** no hay trabajo del cliente pendiente. Todo
  consumo se atribuye a un proyecto, para poder justificarlo.

Regla de interfaz: la aplicación muestra **siempre con qué cuenta se está trabajando**.
Imputar trabajo propio a la cuenta del cliente, o al revés, es el error caro.

### Proveedor por tarea, no fijo

El reparto `Claude = planificar` / `Codex = implementar` es el flujo habitual del usuario, no
una restricción. Una tarea lleva proveedor **preferido** y coste estimado **por proveedor**.
Si una cuenta va holgada y la otra apurada, el motor **propone** el cambio con el coste de
ambas opciones; decide el usuario. La calibración es por proveedor y tipo de tarea, nunca un
ratio único entre proveedores.

### Desconocido en una cuenta Team

Sin verificar, y el colector lo trata como **desconocido**, no como cero ni como ausencia de
límite: si la cuota es por miembro o por organización (la respuesta de Pro trae
`member_dashboard_available`), si hay reinicios extraordinarios, si la ventana semanal se
ancla igual, y si hay límites por modelo distintos.

---

## 11. Interfaz

Tecnología en ADR-004. **La interfaz no tiene lógica**: lee del motor y dibuja.

**Principio**: es un entrenador, no un panel. Cada vez que se abre responde *"¿qué tengo que
hacer ahora para no perder cuota?"*, y la respuesta es una instrucción, no un porcentaje.
**Ningún número sin su consecuencia**: "semanal 30 %" no sirve; "te quedan 70 puntos pero
solo 25 son alcanzables antes del reinicio de esta noche" sí.

### Hoy

El número que domina la pantalla es el **objetivo del día** por cuenta:
`puntos_que_faltan / dias_que_quedan`, acotado por la disponibilidad de 2 ventanas al día.

```
HOY · personal-codex    objetivo 32 puntos (2 ventanas)    llevas 0    ●○
HOY · personal-claude   objetivo 26 puntos (2 ventanas)    llevas 12   ◐○
```

Por cuenta, una sola instrucción de este conjunto:

- `Abre sesión ya` — ventana disponible y objetivo pendiente.
- `Espera a las 23:00` — abrir ahora desperdiciaría la ventana.
- `Hoy al 100 %: el día 9 tienes que canjear el reinicio`.
- `Objetivo cumplido, para` — evita el consumo artificial.
- `Sin tareas en la cola: se perderán N puntos` — informa, no inventa trabajo.

Siempre visibles: si la ventana está iniciada, rescatable frente a perdido, fuente y
antigüedad del dato.

### Calendario

Semanal por omisión, mensual conmutable. Bloques de sesión planificados por cuenta con sus
puntos; reinicios naturales; **caducidades útiles** con la declarada en gris al lado; último
arranque de fase A como fecha límite real; días con capacidad en riesgo en rojo; **días
muertos** en gris. Se dibuja desde la salida del motor; no calcula nada.

### Reinicios

Una fila por reinicio: cuenta, caducidad declarada, **caducidad útil**, aplicable ahora, último
arranque de fase A, estado (`salvable`, `en riesgo`, `no salvable`, `canjeado`, `caducado`).
**No existe botón de canjear.** Indica dónde hacerlo.

### Calibración

Estimado frente a real por tipo de tarea, proveedor y modelo, con el valor vigente de puntos
por ventana y su margen de incertidumbre.

### Notificaciones

Desde el daemon, no desde la interfaz (ADR-004). Solo cuatro tipos: aviso principal calculado
en `ultimo_arranque_A`; recordatorios a 8 días, 4 días y 24 h de la caducidad útil; ventana
disponible con objetivo pendiente; cierre de un reinicio que pasa a no salvable. **Techo: una
notificación por hora.** Una herramienta que avisa de más se silencia.

### Plan de construcción

1. Web servida por el propio `aisched` en `localhost`, para iterar el diseño rápido.
2. El mismo código dentro de un `.app` nativo de Swift con icono en la barra de menús (ADR-005).
