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
| Lectura del Keychain de Claude | Autorizada y realizada; `cedar_ember` confirmado en `RESEARCH.md` §2.2 |
| Disponibilidad personal | **2 ventanas de 5 h al día** |
| Avisos de caducidad | Aviso principal **calculado** en `ultimo_arranque_A`, más recordatorios fijos a 8 días, 4 días y 24 h. Tres días fijos se descartan: con 2 ventanas al día hacen falta 6,2 días en Codex y 7,7 en Claude (`RESEARCH.md` §8.4) |

**No quedan bloqueantes.** La Fase 1 y la Fase 2 están listas para implementar.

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

**F1-1 a F1-8 hechas y verificadas (2026-12-02).** Implementadas por Codex, revisadas por
Claude. Con Go 1.27.4: `go build`, `go vet` y `go test` limpios; `gofmt` aplicado; cobertura
de `internal/engine` 100 % e `internal/collect` 96,7 %; los nueve escenarios de F1-8 pasan;
binario sin CGO. Ejecutado contra las dos cuentas reales con resultado correcto: ventanas,
fuentes, antigüedades e inventario de reinicios de ambos proveedores.

**F1-9 a F1-11 implementadas y verificadas (2026-12-02).** Validación con Go 1.27.4,
pruebas locales de aislamiento y migración de SQLite v2 a v3 con una copia reconstruida
a partir de las filas de la instalación. La búsqueda rápida compara siete días de
directorios; `collect --since` permite importar eventos de sesiones anteriores.

### F1-1 · Esqueleto del proyecto · hecha · Codex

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

### F1-2 · Modelo normalizado · depende de F1-1 · hecha · Codex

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

### F1-3 · Colector de la API de Codex · depende de F1-2 · hecha · Codex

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

### F1-4 · Colector de rollouts de Codex · depende de F1-2 · hecha · Codex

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

### F1-5 · Colectores de Claude · depende de F1-2 · hecha · Codex

`internal/collect/claude_snapshot.go` — lee el snapshot que `claude-hud` ya escribe en
`~/.local/share/aisched/claude-usage.json`. Esquema real:
`five_hour.{used_percentage,resets_at}` y `seven_day.{...}` con **epoch en segundos**, más
`model_scoped[].{display_name,utilization,resets_at}` con `utilization` 0–100 y
**`resets_at` en ISO-8601**. Los dos formatos de fecha coexisten.

`internal/collect/claude_api.go` — `GET https://api.anthropic.com/api/oauth/usage?cedar_ember=1`.
Credenciales del Keychain, servicio `Claude Code-credentials`, bloque `claudeAiOauth`.
Cabeceras: `Authorization: Bearer`, `anthropic-beta: oauth-2025-04-20` y
`User-Agent: claude-cli/<versión real detectada> (external, cli)`.

**El `User-Agent` es un requisito funcional.** Con una versión antigua la respuesta llega
con `cedar_ember.eligible: false` e `ineligible_reason: "cli_version"` y **sin inventario**.
Hay que detectar la versión de Claude Code instalada en tiempo de ejecución, no fijarla.
Esquemas reales completos en `RESEARCH.md` §2.2: usarlos como fixtures literales.

Preferir `utilization_precise` sobre `utilization` cuando esté presente, y usar `limits[]`
como forma canónica de las ventanas. Persistir `seven_day_breakdown`
(`window_started_at` y reparto por producto) para la Fase 5.

**Aceptación**: el colector de snapshot parsea los dos formatos de fecha (epoch e
ISO-8601) en cualquier campo; `used_percentage` ausente o nulo deja la ventana ausente,
nunca a cero; respeta el umbral de frescura (300 000 ms por omisión) y marca la muestra como
obsoleta si lo supera. El colector de API detecta la versión de Claude Code y produce un
error accionable si `ineligible_reason == "cli_version"`; un token sin `user:profile`
produce un error que nombra el problema; `usable_now` y `use_requires_limit` se persisten,
y las reglas de recuento de `RESEARCH.md` §2.2 se respetan (`usable_now` **no** se usa para
contar disponibles); `seven_day_opus`/`seven_day_sonnet` en `null` dejan las ventanas
ausentes y **no** se interpretan como ausencia de límites por modelo.
**Seguridad**: el token del Keychain no se copia a disco, no se registra y no sale del
proceso salvo hacia `api.anthropic.com`.

### F1-6 · Persistencia · depende de F1-2 · hecha · Codex

`internal/store`. Esquema SQLite de `ARCHITECTURE.md` §5 con migraciones versionadas.
Histórico *append-only*.

**Aceptación**: `collect` dos veces sobre la misma lectura no duplica (clave de
idempotencia `provider` + `source` + `captured_at`); el esquema se crea solo en el primer
uso; tests de migración desde base vacía y desde la versión anterior; los reinicios se
guardan por `id`, de modo que un reinicio canjeado o caducado se detecta por cambio de
`status` y no por desaparición.

### F1-7 · Resolución de fuentes y comandos `status` y `collect` · depende de F1-3..F1-6 · hecha · Codex

`internal/collect/resolver.go` más los comandos. El resolutor aplica la prioridad por
proveedor de `ARCHITECTURE.md` §4 y, ante un fallo, **devuelve el último dato conocido con
su antigüedad visible**, nunca un silencio ni un cero.

**Aceptación**: `aisched status` muestra por proveedor el % usado de cada ventana, **si la
ventana está iniciada o no**, el próximo reinicio en hora local y UTC cuando sea real, las
ventanas por modelo si existen, el inventario de reinicios con sus caducidades, y la fuente
y antigüedad de cada dato. Con todas las fuentes caídas informa de qué falta y cómo
arreglarlo, y sale con código distinto de cero. `--format json` disponible.
`aisched collect` es idempotente y apto para cron.

### F1-8 · Tests de escenarios de consumo y reinicio · depende de F1-6 · hecha · Codex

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

### F1-9 · Modelo de cuentas · depende de F1-8 · hecha · Codex

Diseño en `ARCHITECTURE.md` §10. **`Account` pasa a ser la entidad de primer nivel**: un
proveedor ya no tiene una cuota, tiene N cuentas, cada una con sus ventanas, su inventario de
reinicios y su política.

Tres cuentas previstas:

| ID | Proveedor | Plan | Política | Credenciales |
|---|---|---|---|---|
| `personal-claude` | claude | pro | `maximize` | `CLAUDE_CONFIG_DIR` sin definir → servicio `Claude Code-credentials` |
| `personal-codex` | codex | plus | `maximize` | `CODEX_HOME` = `~/.codex` |
| `cliente-1` | claude | team | `mixed` | `CLAUDE_CONFIG_DIR` = `~/.claude-cliente` → servicio `Claude Code-credentials-c0ea7e44` |

Cambios:

- Tipo `Account` en `internal/model` con `ID`, `Provider`, `Plan`, `Owner`, `Policy`
  (`maximize` | `mixed`), `ConfigDir`, `Snapshot` y `Projects`.
- `AccountID` obligatorio en `Sample`, `Window` y `ResetCredit`, y en las tablas
  correspondientes. **Migración de esquema versionada**: las muestras ya existentes se
  asignan a `personal-claude` o `personal-codex` según su proveedor.
- Cuentas declaradas en `~/.config/aisched/config.toml` como tabla `[[account]]`. Sin
  ninguna declarada, se crean implícitamente las dos personales, para que la instalación
  actual siga funcionando sin tocar la configuración.
- **Nombre del servicio del Keychain de Claude calculado, no fijado**: sin `ConfigDir`,
  `Claude Code-credentials`; con `ConfigDir`, `Claude Code-credentials-` seguido de los 8
  primeros caracteres hexadecimales del sha256 de la ruta absoluta normalizada en NFC. La
  regla viene del propio binario de Claude Code, `RESEARCH.md` §2.5.
- Codex por cuenta: `auth.json` y `sessions` se resuelven dentro del `CODEX_HOME` de la cuenta.
- Snapshot de `claude-hud` por cuenta: cada cuenta de Claude declara su propio fichero.
- `aisched status` agrupa por cuenta y muestra la política. `--account <id>` filtra.

**Aceptación**: test de tabla del nombre del servicio con los dos vectores conocidos
(`/home/usuario/.claude-cliente` → `c0ea7e44`; `/home/usuario/.claude-trabajo` →
`0b347b51`) y con el caso sin `ConfigDir`; la migración conserva todas las muestras
existentes; una cuenta declarada sin login produce `SourceUnavailable` con la orden exacta
para iniciar sesión, **sin afectar a las demás cuentas**; las muestras de dos cuentas del
mismo proveedor nunca se mezclan; la instalación actual sin `[[account]]` sigue dando el
mismo `status` que antes.
**Seguridad**: igual que F1-3 y F1-5. Ningún token en salidas, logs ni errores.

### F1-10 · Política mixta y atribución · depende de F1-9 · hecha · Codex

Para la cuenta `cliente-1`, política `mixed` con dos bolsas dentro de la misma cuenta:

- **Reservada**: presupuesto semanal para el trabajo del cliente, en puntos. Configurable.
- **Excedente**: lo que quede por encima de la reserva.

En esta fase solo se **modela y se muestra**; la liberación del excedente la decide el motor
de la Fase 2. Hay que dejar preparado:

- Campo `reserved_points` por cuenta en la configuración.
- `aisched status` muestra, para una cuenta `mixed`, consumo, reserva y excedente
  disponible por separado.
- Registro de **proyecto** en cada muestra cuando se conozca, para poder justificar el
  consumo ante el cliente.

**Aceptación**: una cuenta `maximize` no muestra bolsas; una `mixed` sin `reserved_points`
lo indica como configuración incompleta en lugar de asumir cero; la reserva nunca se
presenta como capacidad perdida.

### F1-11 · Búsqueda rápida de rollouts por fecha de modificación · depende de F1-4 · hecha · Codex

La búsqueda rápida de `codex_rollout.go` se detiene en el directorio de día más reciente con
muestras. Una sesión iniciada un día anterior que siga recibiendo eventos puede tener datos
más nuevos que los del día en curso. Ordenar los ficheros candidatos por fecha de
modificación en lugar de por nombre de directorio.

**Aceptación**: test con una sesión de ayer modificada hoy y una de hoy más antigua; gana la
de ayer. La búsqueda rápida sigue sin recorrer el árbol completo.

### F1-12 · Prioridad de Claude y consumo monótono · depende de F1-9 · hecha · Codex

**Fallo real observado el 2026-12-02.** El snapshot de `claude-hud` lo escriben todas las
sesiones abiertas de Claude Code sobre el mismo fichero, y las sesiones dormidas envían
porcentajes de hace días. Con cuatro sesiones abiertas (tres de ellas de 5 a 7 días) el
fichero daba semanal 27 % y ventana de 5 h nula; la API, en el mismo instante, 35,5 % y
62,4 %. Detalle en `ARCHITECTURE.md` §5, invariante 4.

Cambios:

1. **Invertir la prioridad de Claude** en el resolutor: `claude-api` primero, `claude-hud`
   solo como respaldo cuando la API no esté disponible. Por cuenta.
2. **Invariante 4, para todas las fuentes y proveedores**: dentro de una misma ventana (mismo
   `resets_at`), una muestra con menos `UsedPercent` que la anterior conocida es obsoleta
   aunque su `captured_at` sea nuevo. Se persiste igual (histórico *append-only*), pero
   marcada como descartada con su motivo, y el resolutor no la publica.
3. Cuando el respaldo `claude-hud` se use, `status` debe decir explícitamente que es el
   respaldo y por qué no se usó la API.
4. Una ventana nula en el snapshot **no borra** una ventana conocida de la API en el mismo
   periodo: ausente en una fuente no significa ausente.

**Aceptación**: test con el caso real (API 35,5 % y snapshot 27 % en el mismo `resets_at`):
se publica 35,5; test de una muestra decreciente de Codex en la misma ventana: descartada;
test de un reinicio legítimo (cambia `resets_at`): el descenso **sí** se acepta, sin romper los
escenarios 3 y 4 de F1-8; test de ventana nula en el snapshot con ventana conocida en la API.
Todos los tests existentes siguen pasando.

### F1-13 · Ventana semanal de la API de Claude ignorada · depende de F1-12 · en revisión · Codex

**Fallo real, observado el 2026-12-02 al invertir la prioridad en F1-12.** La API de Claude
**nunca** ha producido la ventana semanal: en la base de datos real todas las semanales de
`personal-claude` vienen de `claude-hud`. El snapshot lo tapaba; con la API como fuente
principal, la cuenta se queda sin ventana semanal.

Causa: en la respuesta real, `limits[]` usa `"kind": "weekly_all"` con `"group": "weekly"`
(esquema documentado en `RESEARCH.md` §2.2). El `switch` de `claude_api.go` solo reconoce
`"seven_day"` y `"weekly"` antes de la corrección. El fixture anterior
`testdata/claude-api.json` no ejercitaba la forma real de `limits[]`.

Cambios:

1. Reconocer `weekly_all` como semanal general. Usar `group` como respaldo cuando `kind`
   no se reconozca, y dejar constancia de cualquier `kind` desconocido en los avisos, nunca
   descartarlo en silencio.
2. Si `limits[]` está presente pero no aporta una ventana que sí traen los campos de primer
   nivel (`five_hour`, `seven_day`), usar la de primer nivel.
3. **Sustituir el fixture por la respuesta real completa** capturada el 2026-12-02 (bloque
   `limits[]` incluido, con `kind`, `group`, `percent`, `percent_precise`, `severity`,
   `scope`, `is_active`, `resets_at`), con los identificadores y la cuenta anonimizados.

**Aceptación**: con el fixture real se publican la ventana de 5 h y la semanal, ambas desde
la API y con `percent_precise`; test de un `kind` desconocido que queda en avisos; test de
`limits[]` sin semanal con `seven_day` presente. Todo lo existente sigue pasando.

**Regla que deja este fallo**, para `AGENTS.md`: los fixtures de un colector se construyen a
partir de una respuesta real capturada, no a mano.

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

**Afectada por el multicuenta.** Todo el motor opera por cuenta, no por proveedor. La
política `maximize` es la diseñada hasta ahora. La política `mixed` añade una regla: el
excedente de la cuenta del cliente solo se libera cuando la ventana semanal está a punto de
reiniciar **y** no hay trabajo de ese cliente pendiente en la cola. Si hay trabajo del cliente
pendiente, el excedente no se ofrece aunque sobre cuota.

El motor de caducidades es el componente central del proyecto y entra ya en esta fase,
porque es el que resuelve el problema real: no perder reinicios ni cuota.

**Estado (2026-12-02).** F2-1 y F2-2 hechas por Claude en `internal/engine/plan`, con el
comando `aisched plan`. Verificado contra las cuentas reales. Los tres casos reales de F2-2
son tests, más el encadenado de dos reinicios. F2-3 hecha: presupuesto (rescatable
frente a perdido), objetivo del día, instrucción única y `aisched notify` con los avisos de
`ARCHITECTURE.md` §11, sin repetir ninguno y como mucho uno por hora; agentes de `launchd`
preparados en `deploy/launchd` (`make install-agents`), **no activados**. F2-4 hecha: modos
intensivo, equilibrado y adaptativo (`--mode`); el modo solo cambia el ritmo de hoy y de la
semana, los reinicios se analizan siempre en intensivo. Además, adelantado de la Fase 3:
`aisched serve`, la web en `127.0.0.1:8742` con el diseño aprobado y datos en vivo.

**App de escritorio (2026-12-02).** `desktop/macos` (ADR-005): panel en la barra de menús
con la instrucción, la barra de semana y los próximos reinicios de cada cuenta, ventana con
la web, icono propio y arranque de `aisched serve` si el agente no responde. `make
install-app`. Agentes `launchd` de avisos, web y app **activados** por el usuario.

Decisiones tomadas al implementar, no previstas en la especificación:

- **Se elige la mejor semana para canjear**, no la primera en la que se llega al 100 %. En el
  supuesto conservador, canjear justo antes de un reinicio natural casi no rinde; el motor
  compara las semanas posibles antes de la caducidad y elige la de más valor.
- **`DayStart` = 09:00**: no se planifica abrir ventanas antes de esa hora. Supuesto hasta
  tener las franjas del usuario.
- **Franja de 09:00 a 00:00 entre semana; findes solo si hay cuota en juego**
  (2026-12-03, declarado por el usuario). Los reinicios se evalúan siempre al techo.
- **Dos ventanas al día de ritmo normal, tres de techo** (2026-12-03, petición del usuario:
  perder cuota es lo peor que puede pasar). El techo solo se usa cuando evita perder puntos,
  y entonces el aviso lo dice.
- **`FillTime` = 5 h**: agotar una ventana cuesta la ventana entera de trabajo. Es lo que
  describe el usuario; `quota-burn-for-t3` usa 60 minutos. Calibrable.
- **Lo hecho hoy se mide desde la primera lectura guardada hoy** y la salida dice desde qué
  hora. Solo con lecturas de la misma fuente, y tratando como la misma semana dos reinicios
  a menos de diez minutos, porque cada fuente redondea la hora distinto.

### F2-1 · Ritmo de consumo · depende de F1-6 · hecha · Claude

`internal/engine/burnrate`. Tasa lineal **dentro de la ventana actual**, filtrando el
histórico por el mismo `resets_at` para que un reinicio no contamine la pendiente.
Distinguir explícitamente "pocas muestras" de "poco tiempo de señal": son problemas
distintos con soluciones distintas. Patrón de `claude-quota-planner` (MIT), reimplementado.

**Aceptación**: con menos de dos muestras en la ventana vigente no inventa un ritmo;
con menos de un minuto de señal lo señala como tal y no como falta de muestras; un
reinicio a mitad del histórico no produce una pendiente negativa ni un salto.

### F2-2 · Motor de caducidades · depende de F2-1 · hecha · Claude

`internal/engine/expiry`. Implementa `ARCHITECTURE.md` §6.4: el modelo de dos fases
`gastar → canjear → gastar`, la **caducidad útil** `min(caducidad_declarada,
proximo_reinicio_natural)`, el cálculo de `ultimo_canje_util` y `ultimo_arranque_A`, y la
detección de reinicios **no salvables**.

Disponibilidad: **2 ventanas de 5 h al día**, configurable.

Comando `aisched resets`: por cada reinicio, caducidad declarada, **caducidad útil**, si es
aplicable ahora, último momento útil para canjearlo, último momento para empezar la fase
previa, y si ya no es salvable.

**Tres tests de aceptación con el resultado esperado escrito**, todos con los datos reales
del 2026-12-02:

1. `RESEARCH.md` §8.1 — Codex, dos reinicios (caducidades 2026-12-12 21:10 y 2026-12-26
   05:53), ambas ventanas sin iniciar. La caducidad útil del primero debe salir
   **2026-12-09 18:40**, tres días antes de la declarada.
2. `RESEARCH.md` §8.1, segundo caso — Claude, 30,4 % consumido, reinicio natural en 9,4 h.
   Debe reportar ~25 puntos rescatables y ~45 perdidos, no "quedan 70".
3. `RESEARCH.md` §8.2 — Claude `full-reset-2611`, caducidad declarada 2026-12-10 23:00,
   reinicio natural 2026-12-10 04:00. Caducidad útil: **04:00**.

**Aceptación adicional**: un reinicio cuya fase previa ya no cabe se reporta como no
salvable y **no** genera una recomendación imposible; toda cifra derivada de los puntos por
ventana sale etiquetada como **estimada**; el momento de canje recomendado es "en cuanto la
utilización sea máxima", no "lo más tarde posible"; la distinción de `use_requires_limit`
entre proveedores se respeta (obligatorio en Codex por técnica, en Claude por aritmética).

**Supuesto por verificar en F2-2**: si canjear arranca una semana nueva (`RESEARCH.md` §8.4,
nota final), la fase B no está limitada por la caducidad útil. El motor debe modelarlo como un
parámetro explícito, `redeem_restarts_week`, con valor conservador `false` hasta que se observe
un canje real, y mostrar en la salida qué supuesto está usando.

**Estado (2026-12-03).** Implementado el aprendizaje por proveedor en el histórico de
inventarios y ventanas semanales, con dos lecturas compatibles y exclusión de reinicios
naturales. La verificación con un canje real de Codex sigue pendiente. Implementada
también la proyección móvil de 28 días en CLI, JSON y web, y la selección por menor
racha de días muertos entre opciones de al menos 90 puntos.

### F2-3 · Presupuesto y avisos · depende de F2-2 · hecha · Claude

Comando `aisched budget`: presupuesto semanal restante por proveedor, ritmo actual, y
—separados— **capacidad rescatable y capacidad ya perdida** antes del próximo reinicio.

Avisos:

- **Aviso principal calculado**, disparado en `ultimo_arranque_A`, con mensaje accionable:
  *"tienes un reinicio con caducidad útil el día 9; para aprovecharlo tienes que empezar a
  gastar la cuota semanal el día 3"*.
- **Recordatorios fijos** a 8 días, 4 días y 24 h de la **caducidad útil**.
- **Un aviso de cierre** cuando un reinicio pasa a no salvable, para dejar de recordarlo.

**Aceptación**: el aviso nombra la fecha de arranque, no solo la de caducidad; la salida
separa rescatable de perdido y nunca presenta el restante total como si fuera alcanzable;
no se repite más de una vez por umbral y por reinicio; con la cola de tareas vacía informa
de la capacidad que se perderá y **no propone nada**.

### F2-4 · Bucle de decisión y modos · depende de F2-2 · hecha · Claude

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
