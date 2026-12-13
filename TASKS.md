# TASKS.md

Tareas pendientes, prioridades y dependencias.

Las tareas están redactadas para delegarse en Codex, con criterios de aceptación
verificables. Contexto obligatorio antes de empezar cualquiera:
[`ARCHITECTURE.md`](ARCHITECTURE.md) y [`AGENTS.md`](AGENTS.md).

Convención de identificadores: `F<fase>-<n>` para trabajo de fase, `C-<n>` para
correcciones de la revisión del 2026-12-05 y `S-<n>` para el contrato con la factoría
(Fase 6). Estado: `bloqueada` · `lista` · `en curso` · `en revisión` · `hecha`.

---

## Decisiones resueltas (2026-12-02)

| Punto | Resolución |
|---|---|
| Documento de partida | No existe; el roadmap de la conversación es la fuente única |
| "Quota Burn for T3" | `Nejilu/quota-burn-for-t3` |
| "CQ" | Sin identificar, cerrado como no aplicable |
| ADR-001 · arquitectura | Aplicación independiente con clientes nativos. **CodexBar no se instala** |
| ADR-002 · optimizador | Heurística en el MVP; OR-Tools se reevalúa en la factoría, no aquí (Fase 4 disuelta, `ROADMAP.md`) |
| ADR-003 · lenguaje | **Go 1.26+** (subido desde 1.23 por `golang.org/x/text` v0.44) |
| Lectura en vivo de los endpoints de Codex | Autorizada y realizada; esquemas en `RESEARCH.md` §2.1 |
| Snapshot de `claude-hud` | Activado en `~/.claude/claude-hud.json` |
| Repositorio git | Creado, rama `main` |
| Lectura del Keychain de Claude | Autorizada y realizada; `cedar_ember` confirmado en `RESEARCH.md` §2.2 |
| Disponibilidad personal | **2 ventanas de 5 h al día** |
| Avisos de caducidad | Aviso principal **calculado** en `ultimo_arranque_A`, más recordatorios fijos a 8 días, 4 días y 24 h. Tres días fijos se descartan: con 2 ventanas al día hacen falta 6,2 días en Codex y 7,7 en Claude (`RESEARCH.md` §8.4) |

**Fases 0 a 2 cerradas.** La 2 la cerró el usuario el 2026-12-08 tras revisarla contra las tres
cuentas reales. La Fase 6 (contrato con la factoría) se cerró el 2026-12-10. La fase abierta es la **3**, pendiente de revisión del usuario (`ROADMAP.md`).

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

Módulo Go `github.com/eldodas/aisched`, Go 1.26+. Estructura de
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

> **Nota del 2026-12-07.** La política de la cuenta del cliente en la tabla es la que se
> preveía al especificar `F1-9`. El usuario decidió el 2026-12-03 configurarla como
> `maximize`, **sin reserva**, y así está en su configuración real. La política `mixed` sigue
> implementada y disponible para otros casos; simplemente no se usa hoy. Ver `F1-10`.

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

### F1-13 · Ventana semanal de la API de Claude ignorada · depende de F1-12 · hecha · Codex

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

### F2-5 · Puntos por ventana por cuenta · depende de F1-9 y F2-1 · hecha · Codex

`plan.Defaults` (`internal/engine/plan/sim.go:75`) asigna 13 puntos por ventana a toda
cuenta de Claude y 16 a toda cuenta de Codex, en función del proveedor y nada más. Esas
semillas vienen de `quota-burn-for-t3`, que las declara estimaciones ajustables, y la de 13
corresponde al plan Pro. La cuenta `cliente-1` es Team: su presupuesto semanal es mayor,
así que una ventana de 5 h completa consume un **porcentaje menor** de la semana. Con la
semilla de Pro el motor cree que esa cuenta se agota en unas 7,7 ventanas, deja de proponer
trabajo antes de tiempo y pierde cuota, que es exactamente lo que el proyecto existe para
evitar. El problema es del modelo, no de esa cuenta: cualquier plan distinto del semilla
reproduce el mismo error.

Cambios:

- **Override explícito**: clave opcional `points_per_window` por `[[account]]`, parseada en
  `setAccount` (`internal/config/accounts.go:23`), con campo `PointsPerWindow *float64` en
  `model.Account`. Validación equivalente a la de `reserved_points`: número finito, mayor
  que cero y no mayor que 100. Ausente significa ausente, no cero.
- **Parámetros por cuenta, no por proveedor**: `cmd/aisched/plan.go:124` construye hoy los
  `Params` con `plan.Defaults(pr.Account.Provider, time.Local)`. Pasa a resolverse por
  cuenta, con este orden de precedencia: override de configuración, calibración observada,
  semilla del proveedor.
- **Calibración observada**: función nueva en `internal/engine/plan`, con la misma forma que
  `plan.DetectRedemptions`, que deriva el ratio del histórico de la cuenta. Para cada ventana
  de sesión que avanza sin que cambie el `resets_at` semanal, el ratio es el incremento del
  porcentaje semanal dividido por la fracción de sesión consumida. Hay que distinguir
  explícitamente los tres casos que F2-1 ya separa: sin muestras, con muestras pero sin
  consumo, y con señal suficiente. Una ventana parcial sirve normalizada, pero se registra
  con menos confianza que una completa.
- **Persistencia por cuenta**: el ratio se guarda en `learned.json`
  (`cmd/aisched/learned.go:17`), hoy indexado solo por proveedor. El ratio tiene que ir
  indexado por `account.ID`. El cambio de esquema conserva lo ya aprendido. En esta tarea
  **no** se toca el indexado de `Restarted`; ver la pregunta abierta de abajo.
- **Procedencia visible**: `aisched plan` y `aisched status` dicen de dónde sale la cifra:
  configuración, observación (con cuántas ventanas y desde qué fecha) o semilla heredada.
  Una semilla heredada nunca se presenta como medida.

**Aceptación**: test de tabla del orden de precedencia, con los tres orígenes sobre la misma
cuenta; un `points_per_window` inválido (cero, negativo, NaN, mayor que 100 o no numérico) se
rechaza con el mismo tipo de error de configuración que `reserved_points` y nombrando la
clave; una cuenta sin observaciones mantiene 13 o 16 y la salida lo etiqueta como semilla
heredada; una cuenta con la ventana semanal al 0 % no produce observación y no inventa un
ratio; el ratio nunca se calcula cruzando dos `resets_at` semanales distintos; un
`learned.json` previo con un canje aprendido lo conserva tras la migración; dos cuentas del
mismo proveedor con ratios distintos nunca comparten la cifra, verificado con
`personal-claude` y `cliente-1`.
**Seguridad**: ninguna credencial ni token en la salida, los logs o los errores.

**Revisado por Claude el 2026-12-07.** Cumple los criterios. `make check` en verde, cobertura de
`cmd/aisched` de 75,2 % a 77,8 %. La precedencia es configuración → observación → semilla; el
cambio en `model.Account` es puramente aditivo (`PointsPerWindow *float64`); `comparable` en
`internal/engine/plan/calibration.go` exige `weeklyReset.Equal(prev.weeklyReset)`, así que el
ratio nunca cruza dos `resets_at` semanales distintos; una sesión sin avance no produce
observación; y `learned.json` conserva los canjes bajo sus claves de proveedor, con la
calibración por cuenta bajo la clave reservada `points_per_window`. El test de dos cuentas de
Claude con cifras distintas (13 heredada frente a 6 propia) está.

**Dos hallazgos de la revisión**, ninguno bloqueante, los dos recogidos como tareas:

- **`C-9`**: la cifra se imprime con hasta seis dígitos significativos y, cuando todas las
  ventanas observadas son completas, sin la etiqueta de estimación. Los porcentajes de entrada
  vienen redondeados a enteros por el proveedor, así que la precisión mostrada no existe.
- **`C-10`**: una ventana cuyo incremento semanal acumulado es 0 se descarta. Por el redondeo a
  enteros, eso puede descartar ventanas reales de consumo semanal bajo, y sesga el ratio **hacia
  arriba** justo en el caso que `F2-5` existe para arreglar.

**Pregunta abierta, no resuelta en esta tarea**: `learned.json` indexa `Restarted` —los
reinicios por semana aprendidos de los canjes reales— por proveedor, así que lo observado en
`personal-claude` se aplica también a `cliente-1`. Bajo el modelo multicuenta eso es
probablemente incorrecto, pero cambiarlo altera un comportamiento ya verificado en F2-2 y
F2-4. Necesita decisión del usuario y tarea propia.

---

## Correcciones de la revisión del 2026-12-05

Vienen de [`REVISION.md`](REVISION.md), que las detalla con evidencia y corrección
propuesta.

> **Numeración.** Dos sesiones trabajan sobre este repositorio y el 2026-12-08 chocaron en
> `C-11` y `C-12`. Antes de añadir una tarea `C-<n>`, comprobar el número más alto que ya existe
> en este archivo, **incluido lo sin commitear**. Van por `C-14`. Aquí van con identificador, orden y criterios para delegarlas. **Van antes de
abrir la Fase 6**: son la base sobre la que se apoya todo lo que exponga el contrato.

### C-1 · Claves de notificación estables · prioridad alta · hecha · Codex

Ver `REVISION.md` §2.1. `notified.json` tiene 19 claves `remind192/…` para el **mismo**
reinicio de Claude y 12 claves `start/…` para el mismo aviso. La clave de cada aviso incluye
`c.RedeemAt` con resolución de minuto, el plan se recalcula cada pocos minutos y la fecha de
canje se mueve con el consumo, así que cada recálculo crea una clave nueva.

La clave de un reinicio pasa a ser `cuenta/ID/caducidad declarada/ordinal del uso`, sin fecha
de canje. El aviso `redeem` se manda una vez por uso. Si la fecha de canje se adelanta más de
12 h respecto a la ya avisada, se manda un aviso nuevo y explícito, con su propia clave.

**Aceptación**: diez recálculos con `RedeemAt` desplazándose de minuto en minuto producen un
solo aviso de cada tipo; un adelanto de más de 12 h produce exactamente un aviso adicional;
un `notified.json` previo sigue siendo legible tras el cambio de esquema de claves.

**Revisado por Claude el 2026-12-07.** Cumple los tres criterios. La clave pasa a ser
`cuenta/ID/caducidad declarada/ordinal`, sin fecha de canje, y la caducidad declarada viene de
`model.ResetCredit.ExpiresAt`, que es una fecha absoluta del proveedor y no un valor derivado
del momento de captura: por eso la clave es estable entre recálculos. El adelanto se deduplica
contra la última fecha **comunicada**, guardada en el mapa `announced` del propio
`notified.json`, no contra la fecha prevista del momento.

**Consecuencia conocida y aceptada**: las claves antiguas se conservan tal cual, así que cada
aviso que siga pendiente se emite **una vez más** con la clave nueva. Es un duplicado único por
aviso pendiente, no un retorno del bucle. Si aparece un aviso repetido justo después de este
cambio, es esto y no una regresión.

### C-2 · Validación de la cabecera `Host` en el servidor · prioridad alta (seguridad) · hecha · Codex

Ver `REVISION.md` §2.3. `serve.go` escucha solo en loopback, pero no valida `Host`. Una
página web cualquiera podría usar *DNS rebinding* —un dominio propio que resuelve a
`127.0.0.1`— y leer `GET /api/plan`, que contiene consumo, reinicios, sus IDs y los
identificadores de cuenta, **incluido el del cliente**. No expone tokens.

Middleware que rechaza con 403 cualquier petición cuyo `Host` no sea `127.0.0.1:<puerto>`,
`localhost:<puerto>` o `[::1]:<puerto>`.

**Aceptación**: `Host: ejemplo.test` recibe 403; las tres formas válidas reciben 200; la app
de Swift, que ya usa `127.0.0.1`, sigue funcionando.

**Revisado por Claude el 2026-12-07.** Cumple. El test cubre trece formas de `Host` sobre las
dos rutas (`/` y `/api/plan`) y comprueba además que una petición rechazada **no llega a la
aplicación**, que es la propiedad que de verdad importa: cuenta las llamadas al constructor del
plan y exige que no aumenten.

**Nit, no bloqueante**: el middleware acepta cualquier puerto numérico, no solo el puerto en el
que escucha. No es un agujero para el ataque que motivó la tarea —un *DNS rebinding* llega con
el dominio del atacante en `Host` y se rechaza por el nombre— pero comparar con el puerto real
sería estrictamente mejor. Segundo nit: `[0:0:0:0:0:0:0:1]:8742` se rechaza aunque sea la
misma dirección que `::1`; los navegadores la normalizan, así que no tiene efecto práctico.

### C-3 · Resumen mensual con planificado, perdido y heredado · prioridad media · hecha · Codex

Ver `REVISION.md` §2.4 y §2.5. Hoy se muestra "semana 4 100,0/174,0 pts", que se lee como si
se perdieran 74 puntos. No se pierden: `Available` suma el saldo con el que empieza el lunes,
que es la parte de la semana anterior y está planificada para lunes, martes y miércoles.

Por cada semana natural se muestran **tres** cifras: planificado, perdido de verdad y saldo
que pasa a la semana siguiente. La etiqueta "disponibles" se quita. Y se unifica el número de
semanas: cuatro completas de lunes a domingo en la terminal y en la web, que hoy discrepan.

**Aceptación**: una semana natural repartida sin pérdidas da `perdido = 0` aunque haya saldo
heredado; terminal y web muestran el mismo número de semanas con los mismos límites.

**Revisado por Claude el 2026-12-07.** Cumple. `MonthTotals` cambia `Available` por `Lost` y
`Carryover`, así que las tres cifras son explícitas y la etiqueta engañosa desaparece. Las
semanas se anclan en lunes con `CalendarEndWeeks(now, p, 4)`, el mismo cálculo que ya usaba la
web, que era la causa de la discrepancia entre cuatro y cinco semanas.

### C-4 · Evento de reinicio anticipado del proveedor · prioridad media · hecha · Claude + Codex

Ver `REVISION.md` §2.2. **Hecho confirmado el 3-dic**: la semana de Codex pasó de 13 % a 0 %
y quedó sin empezar, con el inventario de reinicios intacto. El proveedor puede reiniciar la
semana sin canje y sin aviso.

Lo que funcionó: el detector de canjes no lo tomó por un canje, porque exige estar por encima
del 90 % antes. No se aprendió nada falso.

El hecho está documentado en `RESEARCH.md` §2.6. El monitor emite un evento `early_reset`
cuando la semana cae casi a cero, el inventario sigue intacto y faltaban más de 2 h
para el reinicio previsto. Se requieren dos lecturas compatibles. `notify` manda un
aviso informativo y la web lo muestra durante 24 horas desde la confirmación.

**Aceptación**: fixture con las muestras reales anonimizadas de ese episodio produce un
`early_reset` y un solo aviso; un reinicio natural a su hora no lo produce; un canje real
tampoco.

**Revisado por Claude el 2026-12-07.** Cumple. El fixture
(`cmd/aisched/testdata/codex-early-reset.json`) sale del histórico local real del 3-dic con los
identificadores sustituidos y la procedencia documentada en un README propio: 13 % a las
07:36:49 UTC y tres lecturas siguientes a 0 % con la semana sin iniciar y los dos créditos
intactos. El `resets_at` del fixture (`2026-12-09T17:44:23Z`) coincide con el episodio que
documenta `RESEARCH.md` §8.5.

Los dos discriminadores están bien elegidos. Contra el **reinicio natural**:
`!second.CapturedAt.Before(oldReset)` descarta el evento si la confirmación llega ya pasada la
fecha prevista. Contra el **canje**: `unchangedInventory` compara identidad, estado,
`resets_left`, caducidad y concesión de cada crédito, y además rechaza cualquier crédito en
estado `redeeming`, que es un canje en vuelo que de otro modo podría pasar por inventario
intacto. La confianza se marca `Confirmed` solo al aceptar la segunda lectura compatible, como
exige la regla de datos 6 de `AGENTS.md`.

**Limitación conocida, no defecto**: `unchangedInventory` exige `InventoryKnown` en las dos
lecturas. En Claude, cuando la API está en espera por un 429 y el inventario se restaura de
caché, no se emitirá el evento. Es la elección conservadora correcta —un dato ausente no es un
cero— pero significa que en Claude un reinicio anticipado puede pasar inadvertido.

**Sobre la cobertura**: `make check` muestra `internal/engine` bajando del 98 % al 84 %. No es
una regresión. Los tests de esta tarea viven en `cmd/aisched/early_reset_test.go`, así que la
medición por paquete no los cuenta; con `-coverpkg=./internal/engine/` las tres funciones de
`early_reset.go` dan **100 %**. Lo que conviene arreglar algún día es la medición, no el código:
`make check` mide por paquete y ciega los tests que cruzan paquetes. El fixture está en `cmd/aisched/testdata/codex-early-reset.json`.

### C-5 · Antigüedad e inventario coherentes tras un 429 · prioridad baja · hecha · Codex

Ver `REVISION.md` §2.6. `status` muestra `antigüedad=5s · obsoleta=true · disponibles=unknown`
para Claude: la antigüedad sale de una muestra distinta de la del inventario restaurado de
caché. Debe mostrar la fecha de captura original del inventario y el motivo ("en espera por
429 hasta las HH:MM").

**Aceptación**: con una espera activa, la antigüedad corresponde a la captura del inventario y
el motivo aparece; sin espera, el comportamiento no cambia.

**Revisado por Claude el 2026-12-07.** Cumple. La antigüedad se calcula contra
`inv.CapturedAt`, la captura original del inventario, y el motivo sale como
`· en espera por 429 hasta las HH:MM`. De paso, `SourceUnavailable` gana un campo `RetryAt` y
el caso del 429 se centraliza en un `rateLimited()`, que elimina la duplicación que había entre
las dos rutas que lo construían a mano.

### C-6 · Advertencia de procedencia en `Restarted` · prioridad media · hecha · Codex

**Resuelto por el usuario el 2026-12-07.** `learned.json` indexa `Restarted` —los reinicios
por semana aprendidos de los canjes reales— por proveedor, así que lo observado en
`personal-claude` se aplica también a la cuenta Team. Se **mantiene el indexado por
proveedor** y se añade una advertencia visible.

Razonamiento del usuario: los dos planes probablemente conceden un número **distinto** de
reinicios, pero el mecanismo del reinicio es el mismo. Con los pocos canjes observados que
hay, indexar por cuenta dejaría las dos cuentas sin dato en lugar de con un dato aproximado.
Se revisa si más adelante aparece señal suficiente para separarlas.

Cambios:

- `aisched plan` y `aisched status` indican, cuando el valor de `Restarted` aplicado a una
  cuenta se aprendió en **otra** cuenta del mismo proveedor, de qué cuenta viene. No se
  presenta como propio de la cuenta que se está mostrando.
- La advertencia distingue tres casos, igual que el resto de las cifras del proyecto: valor
  aprendido en esta cuenta, valor heredado de otra cuenta del mismo proveedor, y sin dato.
- No se cambia el indexado ni el esquema de `learned.json`. Esta tarea **no** toca el
  comportamiento ya verificado en `F2-2` y `F2-4`.

**Aceptación**: una cuenta con canjes propios observados no muestra advertencia; una cuenta
sin canjes propios cuyo proveedor sí tiene un valor aprendido muestra de qué cuenta viene; una
cuenta cuyo proveedor no tiene ningún valor aprendido se etiqueta como sin dato y no hereda
nada; un valor heredado nunca se presenta como medido en la cuenta mostrada; los planes que ya
producían `F2-2` y `F2-4` no cambian.

**Revisado por Claude el 2026-12-07.** Cumple los tres casos exactos: observado en esta cuenta,
heredado de otra cuenta **nombrándola**, y sin dato. El indexado por proveedor sigue intacto y
la precedencia del ajuste explícito del usuario se mantiene.

### C-7 · Mantenimiento del repositorio público · prioridad baja · en curso · Codex

Ver `REVISION.md` §4. Sin CI, sin etiquetas y con 380 líneas en `[Sin publicar]` del
changelog. Añadir un flujo con `make check` y `gofmt -l` en cada push; etiquetar `v0.1.0` y
cortar el changelog; actualizar dependencias (`cobra` 1.8.1 → 1.10.2, `golang.org/x/sys`
0.22 → 0.50) con `make check` en verde.

**Aceptación**: CI en verde sobre el repositorio público; `v0.1.0` etiquetada; `make check`
pasa tras actualizar. `staticcheck` y `govulncheck` quedan fuera: instalarlos requiere
autorización (CLAUDE.md, límite 3).

**Estado al 2026-12-07**: hecho el flujo `.github/workflows/check.yml` y preparado el corte del
changelog. **Pendiente**, y no por fallo de la tarea: actualizar `cobra` a 1.10.2 y
`golang.org/x/sys` a 0.50 necesita red hacia `proxy.golang.org`, que el entorno de ejecución no
resuelve; y etiquetar `v0.1.0` y ver el CI en verde requiere empujar al repositorio público, que
es decisión del usuario. Las dos partes pendientes las tiene que lanzar él.

Flujo y corte del changelog preparados. El entorno de trabajo no pudo resolver
`proxy.golang.org` para descargar las versiones indicadas. Quedan pendientes la
actualización de dependencias, la etiqueta del commit de lanzamiento y la
verificación de CI tras publicar los cambios.

### C-8 · Archivado del histórico · prioridad baja · hecha · Codex

Implementa **ADR-006**, decidido el 2026-12-07. La base crece ~1 GB al año y la regla
append-only impide borrar, así que lo antiguo se **archiva**, no se borra.

Cambios:

- Comando nuevo `aisched archive`, **explícito**: nunca se ejecuta solo al arrancar ni desde
  `serve`.
- Las muestras de los últimos 30 días no se tocan. Pasados 30 días se conserva una muestra por
  hora **más** toda muestra en la que cambie el porcentaje de una ventana, toda transición
  entre ventana iniciada y no iniciada, todo cambio del inventario de reinicios y los extremos
  de cada ventana.
- El resto se **mueve** a `history-archive.db`, con el mismo esquema. La base principal queda
  con resolución reducida.
- Los triggers que bloquean `UPDATE` y `DELETE` (`internal/store/store.go`) **no se relajan**.
  El archivado usa su propia ruta explícita y auditada.
- Salida con el rango movido y el número de muestras.

**Aceptación**: ejecutar `archive` dos veces seguidas da el mismo resultado la segunda vez y no
mueve nada (idempotente); ninguna muestra de los últimos 30 días se mueve; ninguna muestra con
cambio de porcentaje, de estado de ventana o de inventario se mueve, verificado con el
histórico real; la suma de muestras de las dos bases es igual a la de antes de archivar;
`plan` y `status` dan el mismo resultado antes y después sobre los últimos 30 días; los
triggers del histórico siguen rechazando `UPDATE` y `DELETE` tras el archivado.
**Seguridad**: el archivo hereda los permisos de la base principal; ninguna credencial en la
salida ni en los logs.

**Cómo se mueve una fila sin relajar el trigger** (hueco cerrado el 2026-12-09, antes de
delegar). El trigger `samples_no_delete` bloquea `DELETE`, así que el archivado **no borra**:
**reconstruye** en una sola transacción. SQLite aplica `PRAGMA foreign_keys=OFF` en la
conexión de archivado antes de `BEGIN IMMEDIATE`. El ajuste rige durante todo el movimiento:

1. `ATTACH` de `history-archive.db` y `INSERT` allí de las muestras a archivar, con sus
   `windows` y `reset_credits`.
2. `CREATE TABLE samples_kept`, `windows_kept`, `reset_credits_kept` e `INSERT` de lo que se
   conserva.
3. `DROP TABLE samples` y renombrar. **`DROP TABLE` no dispara el trigger de `DELETE`**: es la
   misma maniobra que ya usa la migración a la versión 3, y los triggers se recrean con las
   tablas renombradas.
4. `PRAGMA foreign_key_check` **antes** del `COMMIT`. Si devuelve una sola fila, se aborta.

En ningún momento existe una tabla con filas borrables y sin trigger, que es lo que ADR-006
prohíbe. Lo que prohíbe es dejar la puerta abierta, no reconstruir la tabla de forma auditada.

**Criterio de aceptación añadido**: durante el archivado, un `DELETE` directo contra la base
nunca llega a tener efecto. Tras archivar, `PRAGMA foreign_key_check` sale vacío en las
dos bases. En `sqlite_master` siguen presentes los ocho triggers anteriores y los dos de
consumo que incorpora la v5.

**Verificación de la implementación.** Las pruebas de Codex usan bases temporales y capturas
anonimizadas. La comprobación sobre datos reales la hizo Claude el 2026-12-09 con el histórico
desplazado en el tiempo: ver la revisión al final de `S-5`.

**Nota sobre la prioridad.** Se especificó como baja el 2026-12-07 con la base en 15,5 MB. El
2026-12-09 va por 19 MB: ~3,5 MB en dos días, es decir del orden de 1,3 GB al año. Sigue sin ser
urgente, pero la estimación de ADR-006 era correcta y conviene no dejarlo para el final.

### C-9 · Precisión honesta en los puntos por ventana · prioridad media · hecha · Codex

Sale de la revisión de `F2-5`. `windowPoints.description()` (`cmd/aisched/window_points.go`)
formatea la cifra con `%.6g`, hasta seis dígitos significativos, y omite la etiqueta
", estimado" cuando `Confidence` es `Confirmed`, que es el caso en el que todas las ventanas
observadas son completas.

**El problema**: los porcentajes de los que sale el ratio llegan **redondeados a enteros** por
el proveedor. `RESEARCH.md` §8.5 lo documenta con la primera observación real: un ratio de
"14,3" tenía un intervalo verdadero de **11,6 a 17,1**. Así que una salida como
`14,2857 pts por ventana (observación de 3 ventanas desde 2026-12-04)` presenta como exacto y
medido un número con varios puntos de incertidumbre. Choca con la regla de datos del proyecto:
"un número estimado que se presenta como medido es un error, no un detalle de presentación".

Cambios:

- La cifra se muestra con **un decimal**, no con seis dígitos significativos.
- Se propaga el intervalo que impone el redondeo del proveedor: para cada ventana observada, el
  porcentaje semanal y el de sesión tienen ±0,5 puntos, y el ratio hereda el intervalo
  resultante. La salida lo muestra, por ejemplo `14,3 pts por ventana (observación de 3
  ventanas desde 2026-12-04, entre 11,6 y 17,1)`.
- Mientras el intervalo sea más ancho que ±1 punto, la cifra **nunca** se presenta sin marca de
  estimación, aunque todas las ventanas sean completas. `Confirmed` queda reservado para un
  intervalo estrecho.
- El intervalo viaja también en el JSON de `/api/plan`, dentro de `window_points`.

**Aceptación**: una calibración de una sola ventana completa muestra intervalo y marca de
estimación; el intervalo calculado para el caso de `RESEARCH.md` §8.5 (semanal 3, sesión 21)
cae en 11,6–17,1; ninguna salida muestra más de un decimal; una cifra de configuración y una
semilla heredada siguen etiquetadas como hasta ahora; el intervalo aparece en el JSON.

**Revisado por Claude el 2026-12-07.** Cumple. `TestCalibrationIntervalFromResearch` reproduce
el caso documentado y comprueba el intervalo exacto: con semanal 3 y sesión 21,
`100 × 2,5 / 21,5 = 11,63` y `100 × 3,5 / 20,5 = 17,07`, que redondean a 11,6 y 17,1. El
intervalo de cada ventana se pondera por su fracción de sesión observada, igual que el ratio,
así que el intervalo agregado y la cifra son coherentes entre sí. Y la puerta de `Confirmed`
pasa a exigir **más de una ventana**, lo que cierra el caso de §8.5: una sola observación nunca
se presenta como medida.

### C-10 · Las ventanas con incremento semanal cero no se descartan · prioridad media · hecha · Codex

Sale de la revisión de `F2-5`. En `CalibratePointsPerWindow`
(`internal/engine/plan/calibration.go`) el filtro `!(ratio > 0 && ratio < math.Inf(1))`
descarta toda ventana cuyo incremento semanal **acumulado** sea 0.

**Por qué importa**: el porcentaje semanal llega redondeado a enteros, así que una ventana que
de verdad consumió una fracción semanal pequeña puede registrar 0. Descartarla sesga el ratio
**hacia arriba**, porque se tiran precisamente las observaciones que lo bajarían. Y la cuenta
Team es justo la que se espera que consuma una fracción semanal **menor** por ventana. O sea,
el sesgo actúa contra el caso que `F2-5` existe para arreglar.

Cambios:

- Una ventana con sesión avanzada y semanal a 0 **no se descarta**: aporta una cota superior.
  Con el redondeo, un 0 observado significa "menos de 0,5 puntos", así que el ratio de esa
  ventana está en el intervalo (0, 0,5/fracción de sesión].
- Esas ventanas se cuentan aparte en `WindowCalibration`, como
  `ZeroWeeklyWindows`, y se reflejan en la procedencia: una calibración donde dominan las
  ventanas de semanal cero se declara de **baja confianza**, no se presenta como un ratio
  medido.
- No se inventa un valor: si **todas** las ventanas observadas tienen semanal 0, el estado
  sigue sin ser `ObservedSignal` y se usa la semilla, pero la salida dice que hay señal
  insuficiente por redondeo, no que no haya datos.

**Aceptación**: un histórico con una ventana completa de semanal 0 produce una cota superior y
no se descarta en silencio; un histórico de solo ventanas de semanal 0 no produce
`ObservedSignal` y la salida distingue "sin datos" de "señal por debajo de la resolución del
proveedor"; el ratio resultante de un histórico mixto es **menor o igual** que el que da el
código actual, nunca mayor; los casos del test de tabla de `F2-5` que ya pasaban siguen dando
el mismo resultado.

**Revisado por Claude el 2026-12-07.** Cumple. El filtro pasa de `ratio > 0` a `ratio >= 0`, así
que las ventanas de semanal cero entran en la suma: suben el denominador sin subir el numerador,
con lo que el ratio resultante es **estrictamente menor** que el del código anterior, que es el
criterio que pedía la tarea. Con todas las ventanas a cero el estado es `BelowResolution`,
`Points` queda nulo y se usa la semilla, pero la salida dice "señal insuficiente por redondeo
del proveedor" en vez de "sin datos", que era la distinción que importaba.

**Nit, no bloqueante**: en la rama de semanal cero la cota superior suma un `0,5` fijo en lugar
de aplicar la misma fórmula ponderada que la otra rama (`sesión × 0,5 / (sesión − 0,5)`), y no
comprueba el caso `sesión ≤ 0,5` que la otra rama resuelve con infinito. Con una ventana
completa la diferencia es de 0,0025 puntos, así que no afecta a la puerta de `Confirmed`, que
además exige que todas las ventanas sean completas. Donde se nota es en el intervalo **impreso**
de ventanas parciales con semanal cero: sale más estrecho de lo que debería. Conviene unificar
las dos ramas cuando se toque este cálculo.


### C-11 · Ver la web desde el móvil por la red privada · prioridad media · hecha · Codex

El usuario quiere consultar `aisched` desde el iPhone. El teléfono ya alcanza el Mac por la
red privada (Tailscale), y el camino previsto es **Tailscale Serve** delante del servidor:
TLS y solo dentro de la red privada, con el proxy en el propio Mac. El servidor **sigue
escuchando solo en loopback**; lo que cambia es qué autoridades `Host` acepta.

El problema: Tailscale Serve conserva la cabecera `Host` original
(`<máquina>.<tailnet>.ts.net:<puerto>`), y `requireLoopbackHost` (C-2) la rechaza con 403.

Cambios:

- Nueva clave opcional en `config.toml`, de nivel superior:
  `serve_allowed_hosts = ["<host>:<puerto>", ...]`. Por omisión, vacía: el comportamiento
  queda **idéntico** al actual.
- `requireLoopbackHost` acepta además las autoridades de esa lista: coincidencia **exacta**
  de `host:puerto`, nombre sin distinguir mayúsculas, puerto explícito obligatorio y sin
  comodines ni sufijos (`*.ts.net` no vale, y `evil.<host>` no coincide con `<host>`).
- `loopbackOnly` **no cambia**: `--addr` sigue admitiendo solo loopback.
- La validación de la lista va al cargar la configuración: una entrada sin puerto, con
  puerto 0 o fuera de rango, con comodín, con esquema (`https://`) o con ruta es un error de
  configuración que impide arrancar `serve`, con un mensaje que diga qué entrada falla.
- Al arrancar, `serve` escribe en su log las autoridades extra que acepta, para que exponerlo
  nunca sea silencioso.
- `config.example.toml` documenta la clave con un ejemplo ficticio (`mac.example.ts.net:8742`)
  y una línea que diga que solo tiene sentido detrás de un proxy de la red privada.
- README (inglés y español): una sección corta de cómo verlo en el móvil con
  `tailscale serve --bg --https=<puerto> http://127.0.0.1:8742` y la clave. Sin nombres de
  máquina ni de tailnet reales.
- El plist `local.aisched.serve` **no cambia**: la clave vive en la configuración local.

Fuera de alcance: autenticación propia, escuchar fuera de loopback, rutas nuevas, cambios
en la interfaz web.

**Aceptación**:

- Sin la clave, el test de C-2 sigue pasando entero, sin tocarlo.
- Con `serve_allowed_hosts = ["mac.example.ts.net:8742"]`: `Host: mac.example.ts.net:8742`
  y `Host: MAC.example.ts.net:8742` reciben 200 en `/` y en `/api/plan`;
  `mac.example.ts.net`, `mac.example.ts.net:8743`, `evil.mac.example.ts.net:8742`,
  `mac.example.ts.net.evil.test:8742` y `ejemplo.test:8742` reciben 403, y una petición
  rechazada no llega al constructor del plan, igual que en C-2.
- Las entradas inválidas descritas arriba hacen fallar la carga con un error que nombra la
  entrada; hay test de tabla.
- `--addr 0.0.0.0:8742` sigue rechazándose aunque la lista tenga entradas.
- `make check` y `gofmt` limpios.

**Revisado por Claude el 2026-12-07.** Cumple. El servidor sigue escuchando solo en
loopback. La lista se compara con `Host` entero, sin distinguir mayúsculas, y una petición
rechazada no llega al constructor del plan. Las entradas inválidas impiden arrancar y el
error nombra la entrada. `make check` sale con 0 en el repositorio real.

Dos cambios que no pedía la especificación, revisados y aceptados:

- Una línea en `CHANGELOG.md`.
- `stringList` ya no rechaza las cadenas vacías; ahora lo hace `projects`, su único otro
  uso. Así `serve_allowed_hosts = [""]` da un error que nombra la entrada.

**Nit, no bloqueante**: la configuración acepta un puerto con ceros a la izquierda
(`host:08742`). Como la comparación es exacta, esa entrada no coincidiría nunca con lo que
manda un navegador. Inofensivo.

### C-13 · Concordancia de singular y plural en la salida · prioridad baja · hecha · Codex

*(Era `C-11`. Renumerada el 2026-12-08: la sesión de la factoría usó `C-11` para la tarea de
acceso por la red privada, que ya está implementada, así que esta se mueve.)*

Defectos de redacción observados en la salida real de `aisched plan` el 2026-12-07, todos en
texto que se le muestra al usuario:

- `Hoy caben 1 ventanas` → singular cuando la cifra es 1.
- `1 días muertos` → singular cuando la cifra es 1.
**Aceptación**: un caso con 1 ventana y 1 día muerto se imprime en singular; un caso con 0 y
con 2 o más, en plural; test de tabla sobre las dos cifras con 0, 1 y 2.


### C-12 · Logs acotados y reinicio sin bucle en los LaunchAgents · prioridad media · hecha · Codex

**Revisado por Claude el 2026-12-08.** Cumple, y las dos mitades se protegen entre sí, que es
lo mejor del diseño: `listenWithBackoff` reintenta **solo** ante `EADDRINUSE`, con espera
exponencial de 1 s hasta un tope de 1 minuto y sin rendirse nunca, y eso es seguro
**precisamente porque** `rotatingLog` acota el fichero. Si el puerto se quedase ocupado para
siempre, el proceso escribiría una línea por minuto en un log que no puede pasar de 2 MiB
(el activo más un `.1`, que se sobreescribe en cada rotación). Sin la rotación, ese mismo
reintento sería una fuga de disco.

Detalles verificados: cualquier otro error de `listen` se devuelve sin reintentar; una sola
escritura mayor que el límite se parte en trozos en vez de saltarse la rotación; el fichero se
abre con modo `0600`, que importa porque el log lleva identificadores de cuenta; los dos plist
pasan `plutil -lint` y llevan `KeepAlive SuccessfulExit=false` y `ThrottleInterval 30`.

**Sobre el `make check` que le falló a Codex**: era su sandbox, no el código. Lo lanzó con
`GOPROXY=off`, `GOSUMDB=off` y una `GOCACHE` temporal, y falló con `EPERM`. Con `make check`
normal pasan los nueve paquetes.

**Las cinco rutas `/v1` y `requireLoopbackHost` siguen intactas**, comprobado tras el cambio.

**Los LaunchAgents no se han cargado.** Los plist están cambiados en el árbol y aplicarlos es
decisión del usuario.

Sale de `F0-8` de la factoría, que exige servicios de usuario con logs rotados y reinicio con
espera creciente. Hoy los dos agentes (`serve` y `notify`) escriben en ficheros que crecen
sin límite. Y `local.aisched.serve` tiene `KeepAlive` a `true`: si el puerto está ocupado,
`serve` sale y `launchd` lo relanza cada 10 segundos, indefinidamente. Se vio el 2026-12-08
al reiniciarlo.

Cambios:

- **Log con tamaño acotado.** Nueva opción global `--log-file <ruta>`. Si está puesta, la
  salida que hoy va a stdout y stderr del comando va a ese fichero. Antes de cada escritura,
  si el fichero pasa de 1 MiB, se renombra a `<ruta>.1` (sustituyendo la copia anterior) y
  se empieza uno nuevo. Solo una copia de respaldo. Sin la opción, el comportamiento no
  cambia.
- **`serve` no sale si el puerto está ocupado.** Si `ListenAndServe` falla por dirección en
  uso, reintenta con espera creciente (1 s, 2 s, 4 s… hasta un tope de 60 s), y lo registra
  en el log una vez por intento. Cualquier otro error de escucha sale con código distinto de
  0, como ahora. La validación de `--addr` (solo loopback) sigue antes de todo.
- **Plists.** `serve` y `notify` pasan `--log-file __HOME__/.local/share/aisched/<nombre>.log`.
  `StandardOutPath` y `StandardErrorPath` apuntan a `<nombre>.launchd.log`, que solo recoge
  lo que escape del proceso (pánicos), así que se queda pequeño. En `serve`, `KeepAlive` pasa
  a `<dict><key>SuccessfulExit</key><false/></dict>` y se añade `ThrottleInterval` de 30.
- README (inglés y español): una línea sobre dónde están los logs y su límite.

Fuera de alcance: la app de Swift y su plist, rotación por tiempo, compresión, `newsyslog`
(necesita root).

**Aceptación**:

- Test del escritor: con un límite pequeño inyectado, al superarlo existe `<ruta>.1` con el
  contenido anterior y `<ruta>` empieza vacío; una segunda rotación sustituye a `.1`; nunca
  hay más de dos ficheros.
- Test de `serve` con el puerto ocupado por un listener del propio test: no sale, reintenta
  con esperas crecientes (reloj o función de espera inyectada, sin dormir de verdad) y sirve
  en cuanto el puerto se libera.
- `--addr 0.0.0.0:8742` sigue rechazándose antes de cualquier reintento.
- Los dos plists son XML válido (`plutil -lint`) y conservan el marcador `__HOME__`.
- `make check` y `gofmt` limpios.

---

## Fase 6 — Contrato con la factoría · cerrada el 2026-12-10

Objetivo y criterios en [`ROADMAP.md`](ROADMAP.md). El contrato completo, con formas de
petición y respuesta, está en [`CONTRACT.md`](CONTRACT.md)
(antes vivía en `docs/INTEGRATION.md` del repositorio de la factoría).

**Orden**: `F2-5` (calibración por cuenta) va antes que `S-3`. Un `fit` construido sobre una
semilla sin calibrar responde con un número inventado, y es el endpoint que decide si la
factoría lanza una tarea.

**Regla transversal de todas estas tareas**: ningún endpoint devuelve credenciales, tokens ni
nombres de servicio del Llavero; toda cifra lleva `source`, `observed_at` y `confidence`; una
ventana no iniciada llega con `reset_at` nulo, nunca con la fecha provisional; y `aisched`
sigue funcionando solo, sin la factoría.

| Id | Tarea | Depende de | Estado |
|---|---|---|---|
| `S-1` | Paquete público con los tipos de la API y un cliente HTTP. Solo contrato, sin lógica: hoy todo vive en `internal/` y ningún módulo externo puede importarlo | — | hecha |
| `S-2` | `GET /v1/accounts`, `/v1/capacity`, `/v1/resets`, `/v1/risk`, versionado en la ruta. El `GET /api/plan` actual se queda para la web | `S-1` | hecha |
| `S-3` | `POST /v1/fit`: "¿cabe este consumo estimado en esta cuenta?", con margen de incertidumbre | `S-2`, `F2-5` | hecha |
| `S-4` | Reservas de capacidad: `POST`, `GET` y `DELETE /v1/reservations`, con caducidad, persistencia y descuento sobre la capacidad publicada | `S-2`, `S-3` | hecha |
| `S-5` | `POST` y `GET /v1/consumption` append-only por cuenta, proyecto, tarea, modelo y rol, idempotente y cerrando la reserva | `S-2`, `S-4` | hecha |
| `S-6` | `auth_status` por cuenta como estado persistido y consultable, con `required` pegajoso frente a lecturas ambiguas | `S-2` | hecha |
| `S-7a` | Cliente Go completo: reservas y consumo, con el `409` tipado | `S-4`, `S-5` | hecha |
| `S-7b` | La capa `/v1` sale de `package main` a `internal/server`, sin cambio de comportamiento (ADR-007) | `S-6` | hecha |
| `S-7c` | `api/v1/v1test`: el servidor real sobre un estado de prueba, y la batería de integración por el cliente | `S-7a`, `S-7b` | hecha |

### S-1 · Paquete público con el contrato y el cliente · hecha · Codex

Crea `api/v1`, **fuera de `internal/`**, con los tipos de la API y un cliente HTTP. Solo
contrato: ninguna lógica de planificación, ningún colector, ningún acceso al Llavero.

**Por qué tipos propios y no los de `internal/model`**: Go impide importar `internal/` desde
otro módulo, así que los tipos públicos tienen que ser nuevos. Es deliberado además de
obligado: la superficie pública no queda clavada a los structs internos y `aisched` puede
cambiarlos sin romper a la factoría. La conversión vive en el lado servidor (`cmd/aisched`),
nunca en `api/v1`.

Contenido:

- `Confidence string` con exactamente tres valores: `confirmed`, `estimated`, `unknown`.
  Constantes exportadas. Nada más es válido.
- `Provenance` incrustado en toda cifra: `Source string`, `ObservedAt time.Time`,
  `Confidence Confidence`.
- `Account`: `ID`, `Provider`, `Plan`, `Owner`, `Policy`, `AuthStatus`. **Sin** `ConfigDir`,
  **sin** `Snapshot`, **sin** nombre de servicio del Llavero, **sin** rutas del sistema de
  archivos. `SharedScopeID` se omite: hoy `aisched` no modela cuotas compartidas entre cuentas,
  y un campo vacío que la factoría pudiera interpretar como "no comparte" sería peor que su
  ausencia.
- `AuthStatus string` con tres valores: `ok`, `required`, `unknown`.
- `Window`: `Kind`, `Scope`, `UsedPercent`, `RemainingPercent`, `DurationSeconds`,
  `Started bool`, `ResetAt *time.Time`, más `Provenance`. **`ResetAt` es puntero y vale `nil`
  cuando `Started` es falso.** Es el invariante central de `aisched` y el tipo tiene que hacerlo
  imposible de confundir con una fecha real.
- `WindowPoints`: `Value`, `Source` (`configuration` | `observation` | `inherited_seed`),
  `IntervalMin *float64`, `IntervalMax *float64`, `Windows int`, más `Provenance`.
  `IntervalMax` nulo significa sin cota superior, no cero.
- `ResetCredit`: `ID`, `Title`, `Status`, `ExpiresAt`, `GrantedAt`, `ResetsLeft`,
  `ResetsTotal`, `ApplicableNow *bool`, `UsableNow *bool`, más `Provenance`. Los dos punteros
  son de tres estados: sí, no y desconocido. Un `nil` no es un `false`.
- `Risk`: por cuenta, `AtRiskPercent`, `LatestStart *time.Time`, `UsefulExpiry`,
  `CreditID`, `Status`, más `Provenance`.
- `Client` con `BaseURL`, un `*http.Client` inyectable y un método por endpoint de lectura.
  Timeout por omisión y configurable. Un error de transporte y una respuesta no 2xx devuelven
  errores **distinguibles**, porque la factoría tiene que poder diferenciar "el scheduler no
  está" de "el scheduler dice que no".
- `ErrUnavailable` para el primero y un `APIError` con código y cuerpo para el segundo.

**Aceptación**: `api/v1` compila sin importar nada de `internal/`, verificado con un test que
inspecciona las importaciones del paquete; un `Window` con `Started: false` y `ResetAt`
no nulo se rechaza en la validación del tipo; `json.Marshal` de un `ApplicableNow` nulo produce
`null` y no `false`; deserializar una `Confidence` desconocida falla en vez de pasar como válida;
un servidor que devuelve 500 produce `APIError` y un puerto cerrado produce `ErrUnavailable`;
ningún tipo del paquete tiene campo alguno de credenciales, rutas o nombres de servicio,
verificado con un test que recorre los campos por reflexión y falla ante una lista de nombres
prohibidos.
**Seguridad**: el paquete no lee ficheros, no ejecuta procesos y no abre el Llavero.

**Revisado por Claude el 2026-12-08.** Cumple. Un módulo Go externo importa `api/v1` sin
tocar `internal/`, y hay tests que inspeccionan las importaciones y recorren los campos por
reflexión contra la lista prohibida. La validación rechaza una ventana sin iniciar que traiga
`ResetAt`, y una `Confidence` fuera del contrato falla al deserializar en vez de pasar.
`APIError` y `ErrUnavailable` se distinguen con un transporte inyectado.

### S-2 · Endpoints de lectura `/v1` · depende de S-1 · hecha · Codex

Monta en el `serve` que ya existe, en el mismo `127.0.0.1:8742`, **reutilizando el middleware
`requireLoopbackHost` de `C-2`**. El `GET /api/plan` actual no se toca: lo consume la web y la
app de Swift.

- `GET /v1/accounts` → las cuentas efectivas con `AuthStatus`. Hasta que llegue `S-6`,
  `AuthStatus` se deriva de la última recogida: `ok` si la cuenta se leyó con éxito, `unknown`
  si no hay muestra o la fuente no estaba disponible. **Nunca `ok` por omisión.**
- `GET /v1/capacity?account=<id>` → las ventanas de la cuenta más su `WindowPoints`. Sin el
  parámetro, todas las cuentas. Una cuenta inexistente da 404, no una lista vacía.
- `GET /v1/resets?account=<id>` → el inventario de reinicios con caducidades y los dos campos
  de tres estados intactos.
- `GET /v1/risk` → por cuenta, la capacidad en riesgo de perderse y el arranque más tardío que
  la salva. Sale de `plan.Report`: `Credit.Status`, `LatestStart`, `UsefulExpiry` y `Value`, más
  la pérdida semanal que ya calcula `Month`.

Reglas que valen para los cuatro:

- Versionado en la ruta. Un cambio incompatible sería `/v2` y `/v1` seguiría sirviendo.
- Toda cifra sale con `source`, `observed_at` y `confidence`. Una cifra sin procedencia es un
  error del servidor, no una respuesta incompleta.
- Una ventana no iniciada sale con `reset_at: null`. Jamás con la fecha provisional.
- `confidence: unknown` se emite tal cual. No se sustituye por un valor por omisión ni se
  convierte en ausencia del campo.
- Ninguna respuesta incluye tokens, rutas del sistema de archivos ni nombres de servicio del
  Llavero.
- El plan se reutiliza del mismo caché que ya usa `handlePlan`, con su `refresh`. Estos
  endpoints **no** fuerzan una recogida nueva por petición: la factoría los va a consultar en
  bucle y no puede provocar un 429 al proveedor.

**Aceptación**: las cuatro rutas responden 200 con `Host: 127.0.0.1:8742` y **403** con
`Host: ejemplo.test`, igual que `/api/plan`; una cuenta cuya ventana semanal está sin iniciar
devuelve `reset_at: null` y no la fecha provisional, con un fixture del caso real; una cuenta
con inventario desconocido devuelve `confidence: unknown` y no un cero; `/v1/capacity` de una
cuenta inexistente da 404; cien peticiones seguidas a `/v1/capacity` no disparan más de una
recogida, verificado contando las llamadas al constructor del plan; ninguna respuesta contiene
las cadenas de la lista prohibida de `S-1`, verificado sobre el JSON serializado de las cuatro
rutas; `aisched serve` sigue sirviendo la web y `/api/plan` sin cambios.
**Seguridad**: los cuatro endpoints son de solo lectura. No se añade ninguna ruta de escritura
en esta tarea.

**Revisado por Claude el 2026-12-08, contra el sistema real.** Codex no pudo abrir un socket
TCP en su entorno, así que la prueba de integración de verdad la hice yo: compilé el binario,
lo arranqué en `127.0.0.1:8799` y consulté las cuatro rutas contra las tres cuentas reales.

| Comprobación | Resultado |
|---|---|
| `Host: ejemplo.test` en `/v1/accounts` | **403** |
| `/v1/accounts` | las tres cuentas, sin un solo campo de credenciales |
| `/v1/capacity?account=personal-claude` | ventanas con `remaining_percent`, `started`, procedencia completa y `window_points` con su intervalo |
| `/v1/capacity?account=no-existe` | **404**, no una lista vacía |
| `/v1/resets?account=` de una cuenta con cero créditos | `credits: []` con `confidence: confirmed` |
| `/v1/risk` | el crédito `en_riesgo` sale con `at_risk_percent: 80,95` y `value: 19,05`, que suman 100 |
| Cadenas prohibidas en las cuatro rutas | ninguna |

**Decisión de contrato que tomó Codex y confirmo**: `credits: null` significa inventario
desconocido y `credits: []` significa cero créditos. Es la regla "un dato ausente no es un
cero" llevada al formato de la respuesta, y era justo lo que faltaba por definir.

**Nit, no bloqueante**: en la misma respuesta de `/v1/risk`, un `latest_start` sale con
desplazamiento local (`...+01:00`) y otro en UTC (`...Z`). Los dos son RFC3339 válidos y
apuntan al instante correcto, pero vienen de rutas de código distintas y un contrato debería
normalizar a UTC en el cable. Queda como `C-14`.

**Observación sobre tus datos, no sobre el código**: el campo `owner` sale con el valor de tu
configuración, que hoy identifica al cliente real. La API es solo de loopback, pero la factoría
va a **persistir** ese valor en su propia base y puede acabar en sus registros o artefactos. Si
algún día eso se comparte, el nombre viaja. Cambiarlo en tu configuración es decisión tuya;
`aisched` hace lo correcto al devolver lo que declaraste.

**Resuelto el 2026-12-08.** Decisión del usuario, **comunicada a través de la sesión de la
factoría y no directamente aquí**, así que queda anotada con esa procedencia y conviene que la
confirme antes de implementar `S-4`: las rutas de **escritura** aceptan **solo loopback** e
**ignoran `serve_allowed_hosts`**. El móvil es solo para consultar. Es la opción que yo
recomendaba: más simple, sin gestión de secretos, y la factoría corre en la misma máquina que el
scheduler por diseño.

Implica, para `S-4` y `S-5`: el middleware de escritura no consulta la lista de autoridades
permitidas; `POST /v1/reservations`, `DELETE /v1/reservations/{id}` y `POST /v1/consumption`
devuelven **403** ante cualquier `Host` que no sea una de las tres formas de loopback, aunque
esté configurado para la web. Hace falta un test que lo fije: una autoridad de la tailnet
configurada da 200 en las cinco rutas de lectura y **403 en las tres de escritura**. Sin ese
test, una refactorización futura puede unificar los dos middlewares y abrir las escrituras sin
que nadie lo note.

**Contexto que dio la decisión** (lo que había antes de resolverla): los endpoints de escritura irán sobre el
mismo puerto sin autenticación, así que cualquier proceso local podrá reservar capacidad y
registrar consumo.

Lo que cambia la premisa: el commit `073b433` añade `serve_allowed_hosts`, que permite
autoridades `Host` adicionales para servir la web por la tailnet. El cotejo es exacto sobre la
autoridad completa y la lista está vacía por omisión, así que el comportamiento por omisión no
cambia y el *DNS rebinding* sigue bloqueado. Pero **las rutas `/v1` heredan esa lista**: si se
configura un nombre de la tailnet, el contrato deja de ser solo de loopback y pasa a ser
alcanzable desde cualquier dispositivo de la tailnet.

Para las cuatro rutas de lectura es tolerable: exponen consumo y reinicios, nunca credenciales.
Para `S-4` y `S-5`, que **escriben**, no lo es: un dispositivo de la tailnet podría reservar
capacidad o inyectar consumo falso en la calibración. Antes de `S-4` hay que decidir una de dos:
que las rutas de escritura ignoren `serve_allowed_hosts` y acepten solo loopback, o un secreto
compartido en un fichero con permisos restringidos. **Mi recomendación es la primera**: es más
simple, no añade gestión de secretos, y la factoría corre en la misma máquina que el scheduler
por diseño.

### C-14 · Normalizar las fechas de `/v1` a UTC · prioridad baja · hecha · Codex

*(Era `C-12`. Renumerada el 2026-12-08 por el mismo motivo: `C-12` quedó para los logs
acotados y los LaunchAgents.)*

En una misma respuesta de `/v1/risk`, un `latest_start` sale con desplazamiento local y otro en
UTC, porque se construyen en rutas distintas. Ambos son válidos y el instante es correcto, pero
un contrato versionado no debería variar la representación entre elementos de la misma lista.

Confirmado también en `/v1/fit` el 2026-12-08: `window_points.observed_at` sale con
desplazamiento local mientras el resto de la respuesta va en UTC. Y un segundo defecto del
mismo sitio: cuando la cifra es una **semilla heredada**, `observed_at` lleva la hora actual,
como si se hubiera medido ahora. Una semilla no se observó nunca; ese campo debe ir nulo.

**Aceptación**: toda fecha de las **cinco** rutas de `/v1` se serializa en UTC con `Z`; un test
recorre el JSON de las cinco rutas y falla si encuentra un desplazamiento distinto de `Z`; una
cifra con `source: inherited_seed` sale con `observed_at` nulo y no con la hora actual; los
instantes no cambian, verificado comparando antes y después sobre el mismo fixture.

### S-3 · `POST /v1/fit` · hecha · Codex

**Revisado por Claude el 2026-12-08, contra el sistema real.** Compilé, arranqué en
`127.0.0.1:8798` y consulté el endpoint con las cuentas reales.

| Comprobación | Resultado |
|---|---|
| `Host: ejemplo.test` | **403** |
| `GET /v1/fit` | **405**, solo acepta POST |
| Cuenta inexistente | **404** |
| No reserva ni descuenta | la ventana semanal marca 14 % antes y después de un `fit` de 50 puntos |
| 100 consultas | una sola recogida, caché compartido con `S-2` |

**La respuesta sobre una cuenta con observación propia** (`personal-codex`, 5 ventanas):
`fits: false`, margen −13,5 con intervalo [−14,3, −12,5]. El intervalo entero es negativo, así
que la negativa es firme.

**La respuesta sobre una cuenta con semilla heredada** (la Team): `fits: null`, intervalo
[−20, +67,3] y `confidence: unknown` en el nivel superior. El intervalo cruza el cero, así que
la pregunta es genuinamente indecidible y **el endpoint se niega a contestar en lugar de
adivinar**. Es lo más valioso de todo el contrato: la factoría no puede despachar contra una
cuenta sin calibrar creyendo que le cabe.

**Decisión de diseño que tomó Codex y confirmo**: `FitRequest` incrusta `Provenance`, así que
**quien pregunta tiene que declarar la confianza de su propia estimación**. La incertidumbre se
propaga por los dos lados, no solo por el del scheduler. No estaba en mi especificación y
mejora el contrato.

**Dos defectos menores, los dos del mismo tipo que `C-14`**, cuyo alcance se amplía:

1. En la misma respuesta, `window_points.observed_at` sale con desplazamiento local mientras el
   resto va en UTC con `Z`. Confirma que el problema no es solo de `/v1/risk`.
2. Para una semilla heredada, `observed_at` lleva la hora actual. Una semilla no se observó en
   ningún momento: debería ir nula. `source: inherited_seed` dice la verdad, así que no engaña,
   pero la fecha no significa nada y roza la regla de que una semilla no se presenta como
   medida.

### S-4 · Reservas de capacidad · hecha · Codex

**El único de la Fase 6 que toca el diseño interno.** El store es append-only con triggers que
bloquean `UPDATE` y `DELETE` (`internal/store/store.go`), y una reserva **cambia de estado**:
`held` → `consumed` | `released` | `expired`.

**Por qué las reservas viven aquí y no en la factoría**, que es quien las pide: una reserva
descuenta de una observación, y quien tiene la observación tiene que llevar la cuenta del
descuento. Si viviesen allí, dos procesos restarían de la misma cifra sin verse y dos
ejecuciones concurrentes arrancarían creyendo que les cabe la misma capacidad.

#### Diseño: registro de eventos, no estado mutable

**No se añade una tabla mutable con su propio régimen.** Se añade un registro de eventos
append-only, con los mismos triggers que el resto, y el estado de cada reserva se **deriva**
plegando sus eventos. Así el store conserva una sola regla —nada se sobrescribe— en lugar de
dos regímenes que un `UPDATE` descuidado puede confundir.

Esquema, migración a `Version = 4`:

```sql
CREATE TABLE reservation_events (
  id INTEGER PRIMARY KEY,
  reservation_id TEXT NOT NULL,
  account_id TEXT NOT NULL CHECK(account_id <> ''),
  event TEXT NOT NULL CHECK(event IN ('held','released','consumed')),
  points REAL,
  expires_at INTEGER,
  created_at INTEGER NOT NULL,
  payload TEXT NOT NULL
);
CREATE INDEX reservation_events_by_id ON reservation_events(reservation_id, id);
CREATE INDEX reservation_events_by_account ON reservation_events(account_id, id);
CREATE TRIGGER reservations_no_update BEFORE UPDATE ON reservation_events BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER reservations_no_delete BEFORE DELETE ON reservation_events BEGIN SELECT RAISE(ABORT,'append-only'); END;
```

`consumed` entra en el `CHECK` ahora para que `S-5` no necesite otra migración, pero **`S-4` no
escribe ningún `consumed`**: solo `held` y `released`.

Estado derivado de una reserva, sin ninguna escritura:

- **activa** si tiene un `held` y ningún `released` ni `consumed` posterior, y `expires_at > ahora`.
- **caducada** si tiene un `held` sin cierre y `expires_at <= ahora`.
- **cerrada** si tiene un `released` o un `consumed`.

**La caducidad no necesita barrido.** Nadie tiene que pasar borrando: una reserva huérfana deja
de contar porque la consulta la compara con el reloj. Esto satisface dos criterios de golpe —la
reserva caduca sola y matar el proceso de la factoría no bloquea capacidad de forma permanente—
y hace que ningún fallo de un proceso en segundo plano pueda retener cuota.

#### Rutas

`POST /v1/reservations`. Cuerpo: `account_id`, `points` (puntos porcentuales de cuota semanal,
la misma unidad que `estimated_points` de `S-3`), `ttl_seconds`, `Provenance` y, opcionales,
`project` y `task` como etiquetas. Respuesta `201` con `id` (generado por `aisched`, no por el
cliente), `expires_at` efectivo, el estado, y el **margen restante tras la reserva** reutilizando
`v1.FitMargin` y `v1.WindowPoints`, para que la factoría no tenga que llamar a `fit` después.

- Si la reserva **no cabe**, `409` con el mismo cuerpo y `fits: false`: nada se escribe.
- Si la capacidad es **desconocida**, `409` con `fits: null`. Un dato ausente no es cuota libre.
- `ttl_seconds` se **acota** a `min(solicitado, 6 h, reinicio semanal si la ventana ha empezado)`.
  Más allá del reinicio, el descuento ya no significa nada: la cuota que se reservaba no existe.
  La respuesta lleva el `expires_at` efectivo, no el pedido.

`DELETE /v1/reservations/{id}`. Añade un `released`. **Idempotente**: sobre una reserva ya
cerrada o caducada devuelve `200` con su estado terminal y no escribe nada nuevo; sobre un `id`
desconocido, `404`. Que soltar dos veces no sea un error importa porque la factoría puede
reintentar tras un timeout sin saber si la primera llamada llegó.

`GET /v1/reservations?account=<id>`. Lista las reservas activas con sus puntos y su caducidad.
**Es la recuperación tras un reinicio de la factoría**: sin esta ruta, un proceso que se cae
pierde la pista de lo que tiene retenido y no puede soltarlo.

#### El descuento tiene que verse en lo que ya existe

Sin esto las reservas serían decorativas: dos `fit` consecutivos dirían sí a la misma capacidad.

- `v1.Capacity` gana `held_points` y `held_reservations` (añadir campos, no cambiar los que hay).
- El margen de `POST /v1/fit` sale **neto de las reservas activas** de esa cuenta.
- El intervalo de incertidumbre se desplaza entero: los puntos reservados son una cifra exacta,
  no una estimación, así que se restan igual de `interval_min` y de `interval_max`.

#### Seguridad: las escrituras son solo loopback

Decidido el 2026-12-08, ver la nota de `S-2`. `POST /v1/reservations` y
`DELETE /v1/reservations/{id}` **no consultan `serve_allowed_hosts`** y devuelven `403` ante
cualquier `Host` que no sea una de las tres formas de loopback, aunque haya una autoridad de la
tailnet configurada. `GET /v1/reservations` es de lectura y sigue la regla de las otras cinco.

El middleware de escritura es **una función aparte**, no un parámetro del actual, para que
unificarlos requiera borrar código y no solo pasar una lista vacía.

#### Nota de alcance: cuentas que comparten límite

El modelo de hoy no tiene cuentas que compartan cupo: cada `Account` lleva el suyo
(`internal/model/model.go`). El descuento se lleva **por `account_id`**, y queda escrito aquí
que si algún día dos cuentas comparten límite, el descuento pasa a ser por grupo, no por cuenta.
No se inventa ahora un modelo de grupos que nadie usa.

#### Aceptación

1. **Concurrencia**: dos `POST` simultáneos con puntos que solo caben una vez dan exactamente un
   `201` y un `409`. Test con goroutines en paralelo y `-race`.
2. Una reserva activa reduce el margen de `POST /v1/fit` y aparece en `held_points` de
   `/v1/capacity` por la misma cifra.
3. Con el reloj inyectado por delante de `expires_at`, el margen vuelve **sin que se haya
   escrito nada**: cero filas nuevas en `reservation_events`.
4. `DELETE` suelta; repetido devuelve `200` y no añade un segundo `released`; un `id`
   desconocido devuelve `404`.
5. `GET /v1/reservations` lista lo activo y no lo cerrado ni lo caducado.
6. Append-only intacto: un `UPDATE` o un `DELETE` directos sobre `reservation_events` abortan;
   los triggers de `samples`, `windows` y `reset_credits` siguen ahí; abrir una base `v3`
   existente migra a `v4` sin perder filas.
7. `ttl_seconds` de 30 días se acota, y la respuesta trae el `expires_at` recortado.
8. Capacidad desconocida: nunca concede. `409` con `fits: null` y ninguna fila escrita.
9. **Asimetría de `Host`**: con `serve_allowed_hosts = ["mac.example.ts.net:8742"]` y ese `Host`,
   las cinco rutas de lectura dan `200` y las dos de escritura `403`.
10. `make check` en verde y `gofmt` limpio.

Fuera de alcance: `consumed` (es `S-5`), autenticación propia, escuchar fuera de loopback y
cualquier cambio en los triggers del histórico.

#### Revisión del 2026-12-08 · Claude

Los diez criterios pasan. `make check` en verde, `gofmt` limpio y las pruebas de reservas
aguantan `-race -count=40`. La prueba de concurrencia **monta dos servidores con dos conexiones
distintas al mismo fichero**, no una sola, así que ejercita la contención real y no una
serialización que solo existe dentro de un proceso.

**Integración en vivo contra las tres cuentas reales**, sobre una copia de la base para no
escribir en el histórico de verdad (el sandbox de Codex no puede abrir sockets, así que la hizo
Claude):

- Reserva de 2 puntos sobre `personal-codex`: `201`, `state: held`, y el margen de `/v1/fit`
  baja de 13,308 a 11,308 con `interval_min` de 11,300 a 9,300 e `interval_max` de 15,546 a
  13,546. **El intervalo se desplaza entero y por la misma cifra**, que es el criterio 2.
- `ttl_seconds` de 30 días sobre una petición de las 16:30 devolvió `expires_at` a las 22:30:
  acotado a seis horas.
- 80 puntos: `409` con `fits: false` y `interval_max` −65,454. Nada escrito.
- `DELETE` dos veces: `200` y `200`, los dos con `state: released`, y la base queda con
  exactamente un `held` y un `released`. La segunda llamada **no escribe un segundo evento**.
- `id` desconocido: `404`. `held_points` vuelve a 0 tras soltar.
- Asimetría de `Host` con la autoridad de la tailnet configurada: `200` en las cinco lecturas y
  en `POST /v1/fit`, que es de lectura aunque sea `POST`, y **`403` en `POST /v1/reservations` y
  en `DELETE /v1/reservations/{id}`**.

**Lo mejor del diseño**: la caducidad no escribe nada. El criterio 3 se cumple porque la
consulta compara `expires_at` con el reloj, de modo que no hay barrido, no hay proceso de fondo
y por tanto **no hay ningún fallo de un proceso de fondo capaz de retener cuota**. La ruta donde
podría colarse un error ni existe.

**Un defecto de diseño, no de comportamiento. Queda como `C-15`**: cada petición a
`/v1/capacity`, `/v1/fit` y `/v1/reservations` abre su propia conexión a SQLite y **vuelve a
ejecutar `migrate()`**, que toma un `BEGIN IMMEDIATE` solo para leer `user_version`. Dos
consecuencias. Primera: una ruta de **lectura** puede devolver `500` por `SQLITE_BUSY` si una
escritura tarda más que el `busy_timeout`; hoy las reservas duran milisegundos, así que no se
observa, pero el camino existe. Segunda, y más importante: la garantía de concurrencia descansa
en dos cosas implícitas, `PRAGMA busy_timeout=5000` puesto **dentro de `migrate()`** y
`SetMaxOpenConns(1)`. Quien suba el número de conexiones recibirá conexiones sin `busy_timeout`,
y los `409` se volverán `500` sin que ninguna prueba lo detecte. El `pragma` tiene que ir en el
DSN, no en una función de arranque.

**Dos detalles menores, también en `C-15`**: el `409` lleva `expires_at` de una reserva que no
existe —`id` y `state` van nulos, pero un cliente que mire solo la fecha creerá que retiene algo—
y `GET /v1/reservations?account=<desconocida>` devuelve `200 []` mientras `/v1/capacity` con la
misma cuenta devuelve `404`.

---

### C-15 · La conexión a SQLite se abre una vez, no por petición · prioridad media · hecha · Codex

Detectado al revisar `S-4`. Tres cambios:

1. `PRAGMA busy_timeout=5000` y `foreign_keys=ON` pasan al **DSN** de `sql.Open`, para que los
   lleve cualquier conexión del pool y no solo la que configuró `migrate()`.
2. `planServer` abre el store **una vez** y lo reutiliza: `heldCapacity`, `handleReservations`,
   `handleHoldReservation` y `handleReleaseReservation` dejan de llamar a `store.Open`. Hoy una
   petición de lectura toma un bloqueo de escritura solo para comprobar la versión del esquema.
3. En el `409`, `expires_at` va nulo: sin `id` no hay reserva de la que informar la caducidad. Y
   `GET /v1/reservations?account=<desconocida>` devuelve `404`, igual que `/v1/capacity`.

**Aceptación**: una prueba abre `serve`, lanza una reserva y una lectura concurrentes y la
lectura **nunca** devuelve `500`; subir `SetMaxOpenConns` por encima de 1 no rompe la prueba de
concurrencia de `S-4`; el `409` no trae `expires_at`; la cuenta desconocida da `404` en las dos
rutas; `make check` en verde.

Fuera de alcance: cambiar el régimen de las reservas, tocar los triggers y cualquier ruta nueva.

---

### S-5 · `POST /v1/consumption` · hecha · Codex

Append-only del consumo que **declara** la factoría, etiquetado por cuenta, proyecto, tarea,
modelo y rol. Es el primero del contrato que **recibe** datos en lugar de publicarlos, y de ahí
salen sus tres decisiones difíciles.

#### Decisión 1 · Lo declarado no corrige lo observado

Un dato que la factoría estima **no sobreescribe** uno que el proveedor confirma. El consumo
declarado se guarda **al lado**, etiquetado, y la calibración de puntos por ventana (`F2-5`,
`internal/engine/plan/calibration.go`) **sigue leyendo solo las muestras observadas**.

Para qué sirve entonces: para atribuir. La observación dice *cuánto* se gastó; lo declarado dice
*en qué*. La métrica de éxito del proyecto es "% de cuota consumida en trabajo que se quería
hacer de todas formas", y sin etiquetas no se puede calcular. La Fase 5b (predicción por tarea)
se construye sobre esta tabla.

**Criterio que lo fija**: tras registrar consumo, `window_points` de `/v1/capacity` no cambia ni
en valor, ni en intervalo, ni en `windows`, ni en `source`.

#### Decisión 2 · Idempotencia obligatoria, con clave del cliente

La factoría puede reintentar tras un *timeout* sin saber si la primera llamada llegó. En las
reservas eso era inocuo; aquí **no**: un registro duplicado cuenta el gasto dos veces y
envenena la atribución para siempre, porque la tabla es append-only y no se corrige.

Por eso el cuerpo lleva `client_event_id` **obligatorio**, con `UNIQUE(account_id,
client_event_id)`. Un segundo envío con la misma clave devuelve `200` y el registro que ya
existe, sin insertar nada. Un primer envío devuelve `201`.

#### Decisión 3 · Cerrar la reserva es parte de la misma transacción

Si el cuerpo trae `reservation_id`, el registro de consumo y el evento `consumed` de esa reserva
se escriben **en la misma transacción `BEGIN IMMEDIATE`**. `consumed` ya está en el `CHECK` de
`reservation_events` desde `S-4` justamente para esto, así que no hace falta otra migración de
esa tabla.

Por qué atómico: si se escribiera el consumo y fallase el cierre, la reserva seguiría retenida
sobre cuota ya gastada y la capacidad quedaría descontada dos veces, una por la reserva viva y
otra por el gasto real. Una reserva ya cerrada o caducada devuelve `409` y **no** escribe el
consumo: cerrar algo que ya está cerrado indica que el cliente perdió el hilo, y registrar el
gasto sin poder atribuirlo a su reserva deja los dos lados descuadrados en silencio.

#### Esquema, migración a `Version = 5`

```sql
CREATE TABLE consumption_events (
  id INTEGER PRIMARY KEY,
  client_event_id TEXT NOT NULL,
  account_id TEXT NOT NULL CHECK(account_id <> ''),
  reservation_id TEXT,
  points REAL NOT NULL CHECK(points >= 0),
  project TEXT NOT NULL DEFAULT '',
  task TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL DEFAULT '',
  started_at INTEGER,
  ended_at INTEGER,
  created_at INTEGER NOT NULL,
  payload TEXT NOT NULL,
  UNIQUE(account_id, client_event_id)
);
CREATE INDEX consumption_by_account ON consumption_events(account_id, created_at);
CREATE TRIGGER consumption_no_update BEFORE UPDATE ON consumption_events BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER consumption_no_delete BEFORE DELETE ON consumption_events BEGIN SELECT RAISE(ABORT,'append-only'); END;
```

`points` admite 0: una tarea que no gastó nada medible es un dato, no una ausencia. `started_at`
y `ended_at` son opcionales y sirven para cruzar el gasto con las muestras observadas más
adelante; nulos significan "no declarado", no "ahora".

#### Rutas

`POST /v1/consumption`. Cuerpo: `client_event_id`, `account_id`, `points` (puntos porcentuales
de cuota semanal, la misma unidad que `S-3` y `S-4`), `Provenance`, y opcionales
`reservation_id`, `project`, `task`, `model`, `role`, `started_at`, `ended_at`. Respuesta `201`
con el registro, o `200` con el existente si la clave se repite. **Solo loopback**, con
`requireLoopbackWriteHost`.

`GET /v1/consumption?account=<id>&from=<RFC3339>&to=<RFC3339>&limit=<n>`. Lectura, sigue la
regla de las otras lecturas. `limit` por omisión 100 y **techo 1000**, para que una consulta no
pueda cargar la base entera en memoria. Devuelve lo más reciente primero. Una cuenta
desconocida devuelve `404`, igual que `/v1/capacity`.

#### Aceptación

1. Dos `POST` con el mismo `client_event_id`: `201` y luego `200`, **una sola fila** en
   `consumption_events`, y el segundo devuelve el registro del primero.
2. El mismo `client_event_id` en **otra** cuenta sí inserta: la unicidad es por pareja.
3. Con `reservation_id` de una reserva viva: `201`, la reserva pasa a `consumed`, `held_points`
   de `/v1/capacity` baja en los puntos de esa reserva y el margen de `/v1/fit` sube igual.
4. Con `reservation_id` ya cerrado o caducado: `409` y **ninguna** fila de consumo escrita.
5. Si el `INSERT` del consumo falla, la reserva **no** queda cerrada, y al contrario: probar la
   atomicidad forzando el fallo de la segunda escritura.
6. Tras registrar consumo, `window_points` de `/v1/capacity` es idéntico en valor, intervalo,
   `windows` y `source`. **Lo declarado no entra en la calibración.**
7. `GET` respeta `from`, `to` y `limit`, acota `limit` a 1000, y ordena de más reciente a más
   antiguo.
8. Append-only: `UPDATE` y `DELETE` directos sobre `consumption_events` abortan; los triggers de
   las cuatro tablas anteriores siguen intactos; una base `v4` migra a `v5` sin perder filas.
9. Asimetría de `Host`: con una autoridad de la tailnet configurada, `GET /v1/consumption` da
   `200` y `POST /v1/consumption` da `403`.
10. `make check` en verde y `gofmt` limpio.

Fuera de alcance: predecir consumo por tarea (Fase 5b), corregir observaciones con lo declarado,
`auth_status` (es `S-6`) y cualquier cambio en la calibración.

#### Revisión del 2026-12-09 · Claude

Los diez criterios pasan. `make check` en verde, `gofmt` limpio.

**Integración en vivo contra las tres cuentas reales**, sobre una copia de la base (el sandbox de
Codex no abre sockets, así que las pruebas HTTP las hizo contra los handlers y estas contra TCP):

- Misma `client_event_id` dos veces: `201` y luego `200` devolviendo **el registro del primero**.
  La misma clave en **otra** cuenta: `201`. Cuenta desconocida: `404`.
- Reserva de 3 puntos, luego consumo citándola: `held_points` baja de 3 a 0, la reserva
  desaparece de las activas y el margen de `/v1/fit` sube de 9,153 a 12,153. En la base,
  exactamente un `held` y un `consumed`.
- Repetir el consumo sobre esa reserva ya cerrada, con otra clave: `409` y **ninguna fila
  escrita** —la tabla queda con las tres filas legítimas, sin la cuarta.
- `limit=0` y `from` posterior a `to`: `400`. Orden descendente verificado.
- Asimetría de `Host` con la autoridad de la tailnet: `200` en `GET` y `403` en `POST`.
- **Criterio 6, el que importa**: `window_points` de las tres cuentas es idéntico antes y
  después —valor, número de ventanas y `source`—. `personal-claude` sigue en 19,0476 sobre 3
  ventanas y `personal-codex` en 15,2941 sobre 7. **Lo declarado no entra en la calibración.**

**Hueco de hasta cinco minutos, para que la factoría lo sepa.** Al consumir una reserva, la
retención desaparece y el margen **sube** por esos puntos, porque el descuento de la reserva se
levanta y el gasto real solo aparece cuando el proveedor refresca, como mucho cinco minutos
después. En esa ventana el margen está sobreestimado. No es un defecto de `S-5`: es la
consecuencia de que lo declarado no corrija lo observado, que es la decisión correcta. Lo que
implica para la factoría es concreto: **registrar el consumo al terminar la tarea, no al
empezarla**, y no encadenar una segunda tarea basándose en el margen del minuto siguiente.

### Revisión de `C-8` del 2026-12-09 · Claude

Codex dejó pendiente la comprobación sobre el histórico de la instalación, y con razón: tu base
**solo tiene desde el 2 de diciembre**, así que no hay nada con más de 30 días y `archive` sobre
ella devuelve `0 muestras archivadas`. Esa comprobación era vacía.

Para hacerla de verdad construí una base con **tus payloads reales desplazados en el tiempo**,
de modo que el corte de 30 días cayese por el medio: 5.350 muestras, 2.527 anteriores al corte y
2.826 posteriores. Resultado:

- `908 muestras archivadas entre 2026-11-06 y 2026-11-09`, y la segunda ejecución mueve **0**.
- **Ninguna muestra perdida y ninguna duplicada**: de las 5.350 originales, 4.442 quedan en la
  principal y 908 en el archivo, suma exacta y conjuntos disjuntos. Cero `windows` huérfanas.
- **Ninguna muestra de cambio archivada por error**: calculé por mi cuenta las muestras en que
  cambia algún porcentaje, el arranque de una ventana o el inventario —59 en `cliente-1`, 323 en
  `personal-claude`, 268 en `personal-codex`— y **ni una** está en el archivo.
- Nada posterior al corte se movió, con 1,1 h de margen.
- Las dos bases pasan `foreign_key_check` y conservan sus diez triggers; `UPDATE` y `DELETE`
  directos siguen abortando con `append-only`.

**Lo que no pude verificar como dice el criterio, y por qué.** "`plan` y `status` dan el mismo
resultado antes y después" no se puede comprobar con un `diff`: los dos comandos **toman una
muestra nueva en cada ejecución**, que es su diseño. El control lo confirma —dos `status`
seguidos **sin archivar nada** ya difieren—. Así que verifiqué lo que ese criterio quería
proteger: que los datos de los últimos 30 días y todas las muestras de cambio siguen intactos,
que es lo que `plan` lee.

**Acoplamiento invisible que hay que escribir: `archive` exige que la base no esté en WAL.**
Rechaza con un error explícito si el diario no es de rollback en disco con sincronización
completa, y no mueve nada —lo comprobé poniendo una copia en WAL: `rc=1` y las 4.459 muestras
intactas—. **Negarse es lo correcto**: un `COMMIT` atómico entre dos ficheros necesita el
superjournal, que SQLite no ofrece en WAL, y la alternativa sería un movimiento a medias capaz
de perder muestras. Hoy tu base está en modo `delete` con `synchronous=FULL`, así que funciona.
El riesgo es que alguien active WAL por rendimiento —es la optimización obvia, y la factoría usa
WAL en su propia base— y el archivado deje de funcionar sin que nadie lo note hasta que la base
pese 2 GB. Queda anotado en ADR-006 y en `FEATURES.md`.

---

### S-6 · `auth_status` como estado persistido · hecha · Codex

Hoy `auth_status` se deduce de **el intento en curso** (`accountV1` en `cmd/aisched/serve_v1.go`):
`ok` si la lectura de cuota salió bien, `unknown` en cualquier otro caso. Eso tiene dos defectos
que esta tarea arregla.

**Defecto 1: `required` no se emite nunca.** El valor existe en el contrato (`api/v1/types.go`)
pero ningún camino del código lo produce, así que la factoría no puede distinguir "no he podido
leer" de "tienes que volver a iniciar sesión". `internal/collect` **sí** lo sabe: devuelve un
`*collect.AuthError` con `Expired` o `MissingScope`, y esa señal se pierde por el camino.

**Defecto 2: una lectura ambigua borra una certeza.** Si el token caduca a las 03:00 y a las
09:00 la API responde `429`, el estado pasa de "caducado" a `unknown`, que es *menos*
información que la que ya teníamos. Un dato ausente no es un cero, y tampoco borra un dato
anterior.

#### Decisión 1 · `required` es pegajoso hasta que una lectura buena lo contradiga

Solo dos cosas cambian el estado: **un `AuthError`** lo pone en `required`, y **una lectura de
cuota correcta** lo pone en `ok`. Todo lo demás —`429`, timeout, red caída, instantánea
ausente— **no toca el estado guardado**: la respuesta sigue diciendo `required` desde las 03:00.

Esta es la razón de ser de la tarea. Si un `429` pudiera degradar el estado a `unknown`, persistir
no serviría de nada: bastaría una lectura mala para perder lo que ya sabíamos.

#### Decisión 2 · `unknown` sigue significando "nunca he sabido"

Una cuenta sin ninguna observación guardada responde `unknown` con `since` **nulo**, no `ok`.
Misma regla que las ventanas no iniciadas: sin observación no hay fecha que dar. Y `unknown`
nunca se interpreta como "hace falta iniciar sesión": son estados distintos a propósito.

#### Decisión 3 · Solo se guardan las transiciones

Se escribe una fila **únicamente cuando el veredicto difiere del último guardado** de esa cuenta.
`serve` reconstruye el plan cada 5 minutos y `notify` corre cada 15: guardar cada veredicto
serían ~400 filas al día de "sigue bien". Guardando transiciones, `since` significa de verdad
"desde cuándo", que es el dato que la factoría necesita para decidir si avisarte.

#### Esquema, migración a `Version = 6`

```sql
CREATE TABLE auth_events (
  id INTEGER PRIMARY KEY,
  account_id TEXT NOT NULL CHECK(account_id <> ''),
  status TEXT NOT NULL CHECK(status IN ('ok','required')),
  reason TEXT NOT NULL DEFAULT '',
  source TEXT NOT NULL,
  observed_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX auth_events_by_account ON auth_events(account_id, id);
CREATE TRIGGER auth_no_update BEFORE UPDATE ON auth_events BEGIN SELECT RAISE(ABORT,'append-only'); END;
CREATE TRIGGER auth_no_delete BEFORE DELETE ON auth_events BEGIN SELECT RAISE(ABORT,'append-only'); END;
```

`unknown` **no se guarda**: es la ausencia de filas, no un estado observado. El `CHECK` lo impide
a propósito, para que nadie lo escriba por descuido.

`reason` es un código cerrado y **sin texto libre del proveedor**: `expired`, `invalid_token`,
`missing_scope`. Nada más. Un mensaje del proveedor copiado tal cual puede arrastrar
identificadores, y esta tabla se sirve por HTTP.

#### Contrato

`v1.Account.AuthStatus` se mantiene como está —no se rompe lo que la factoría ya lee— y se añade
al lado:

```go
type AuthState struct {
	Status AuthStatus `json:"status"`
	Since  *time.Time `json:"since"`
	Reason string     `json:"reason,omitempty"`
	Provenance
}
```

`Account` gana `Auth *AuthState`, nulo cuando no hay ninguna observación. `since` es la fecha de
la **transición**, no la de la última lectura.

#### Aceptación

1. Un `*collect.AuthError` guarda `required` con su `reason`, y `/v1/accounts` lo devuelve con
   `since` igual al momento de esa observación.
2. **Un `429` o un timeout posteriores no cambian nada**: el estado sigue `required` y `since`
   sigue siendo el de la primera detección. Ninguna fila nueva.
3. Una lectura de cuota correcta guarda `ok` y `since` pasa a ser el momento de la recuperación.
4. Dos veredictos iguales consecutivos **no** añaden fila: solo las transiciones.
5. Base sin observaciones: `auth_status: "unknown"`, `auth: null`. **Nunca `ok` por omisión.**
6. `reason` solo admite `expired`, `invalid_token` o `missing_scope`. Ningún mensaje del
   proveedor, ningún nombre de servicio del Llavero, ningún token, ni en la respuesta ni en los
   logs. Test que lo fije.
7. Append-only: `UPDATE` y `DELETE` sobre `auth_events` abortan; los triggers de las cinco tablas
   anteriores siguen intactos; una base `v5` poblada migra a `v6` sin perder filas.
8. Las tres cuentas reales siguen respondiendo `ok` con su `since` tras una lectura buena.
9. `make check` en verde y `gofmt` limpio.

Fuera de alcance: avisos del sistema por sesión caducada (si se quieren, es tarea aparte),
reintentar la autenticación, tocar el Llavero y cualquier escritura hacia un proveedor.

#### Revisión del 2026-12-09 · Claude

Los nueve criterios pasan. `make check` en verde, `gofmt` limpio, y la verificación en vivo contra
las tres cuentas reales sobre una copia de la base.

**El criterio 2 es el que importaba, y se cumple de verdad.** Inyecté `required`/`expired` con
seis horas de antigüedad en las dos cuentas personales y forcé después una lectura que falla
—`AISCHED_TIMEOUT=1ms`, con la API activada, que es el caso real de un `429` o de red caída—:

```
personal-codex   ('required','expired','codex-api')   filas 2
personal-claude  ('required','expired','claude-api')  filas 2
```

**Ninguna fila nueva y el estado intacto.** Una lectura ambigua no borra una certeza. Después,
una lectura buena lo devuelve a `ok` y dos lecturas buenas más **no añaden fila**: 7 transiciones
antes y 7 después. Solo transiciones, como se especificó.

Las tres cuentas reales responden `ok` con `since`, `source` y `observed_at`, y una base `v4`
migra a `v6` conservando sus 5.374 muestras y sus doce triggers; `auth_events` rechaza `UPDATE`
y `DELETE`.

**Dos cosas que hizo mejor de lo especificado.** Primera: `RecordAuth` compara e inserta en una
sola sentencia SQL, así que dos procesos no pueden escribir la misma transición dos veces.
Segunda, y es un caso que yo no había previsto: **una captura antigua no puede revertir un estado
observado más tarde** (`observed_at <= ?` en la condición). Sin eso, una muestra rezagada podría
resucitar un `required` ya resuelto.

**Lo mejor del diseño está en `internal/collect/resolver.go`**, y es la distinción que hace que el
criterio 2 funcione: `localCanConfirmAuth`. Una fuente **local** solo puede confirmar `ok` si la
API no se intentó o está desactivada. Si la API se intentó y falló por cualquier motivo que no
sea un `AuthError`, la instantánea local **no** confirma nada, porque un fichero fresco en disco
no demuestra que el token sirva. Esa es exactamente la línea entre "no he podido leer" y "tu
sesión está bien".

**Una consecuencia que conviene saber**: con la API desactivada por configuración
(`allow_codex_api = false`), un `rollout` fresco **sí** confirma `ok`, con `source:
codex-rollout` en la respuesta. Es defendible —un rollout más reciente que el margen de frescura
implica que el proveedor contestó— y es honesto porque la procedencia va a la vista, así que la
factoría puede distinguirlo de un `ok` confirmado por la API. Pero no es la misma cosa, y queda
escrito aquí para que nadie lo lea como equivalente.

### Revisión del lote `C-15`, `C-14` y `C-13` · 2026-12-09 · Claude

Las tres pasan, verificadas en vivo:

- **`C-15`**: 40 lecturas de `/v1/capacity` concurrentes con 6 reservas simultáneas dan
  **40 × `200` y 6 × `201`**, ningún `500`. Era el defecto que yo había encontrado al revisar
  `S-4`: una lectura podía fallar por `SQLITE_BUSY` mientras había una escritura en vuelo. El
  `409` ya no trae `expires_at` de una reserva que no existe, y una cuenta desconocida devuelve
  `404` tanto en `/v1/reservations` como en `/v1/consumption`.
- **`C-14`**: recorrí las seis rutas buscando fechas sin `Z`: **cero**. Y la semilla heredada de
  `cliente-1` llega con `observed_at: null`, que es lo correcto: una semilla no se observó nunca.
- **`C-13`**: «1 día muerto» en singular, «3 días muertos» y «0 días muertos» en plural.

Nota de lo que sigue pendiente y se vio de paso en la salida de `plan`: las ventanas propuestas
siguen saliendo a las 23:00–04:00 y 21:29–02:29, fuera de tu banda de 09:00 a 00:00. Es la
disponibilidad por franjas de la Fase 3, no un defecto de este lote.

---

### S-7 · Pruebas de integración del contrato · hecha, partida en S-7a, S-7b y S-7c

Especificada el 2026-12-09 a partir de la investigación `R-4` de la factoría
(`~/Dev/software-factory/docs/research/AISCHED-API.md`), que pide dos cosas para esta tarea:
`P-3`, completar el cliente Go, y `P-4`, un doble del contrato contra el que probar sin el
servicio vivo. **El diseño del doble cambia respecto a lo que proponía `P-4`**: no es una
reimplementación con fixtures doradas, sino el servidor real montado sobre un estado de prueba.
El motivo está en ADR-007: una reimplementación se desvía en silencio, y aquí la semántica
(`fit`, reservas, idempotencia del consumo) es justo lo que la factoría necesita que no se
desvíe.

"Desde los dos lados" queda así:

- **Lado de `aisched`** (estas tres tareas): la batería de integración recorre las nueve rutas
  **a través del cliente Go** contra el servidor real. Si el cliente y el servidor discrepan en
  algo, falla aquí y no en la factoría.
- **Lado de la factoría** (no es de este repositorio, se le comunica): prueba su código contra
  `v1test`, y opcionalmente contra el servicio vivo **solo con lecturas** (`GET` y `POST
  /v1/fit`). Nunca reservas ni consumo en vivo: quedarían para siempre en una base append-only.

#### S-7a · Cliente Go completo · hecha · Codex

Hoy `api/v1.Client` tiene las cuatro lecturas y `Fit`. Faltan cinco métodos:

```go
func (c Client) HoldReservation(ctx context.Context, r ReservationRequest) (ReservationResponse, error)
func (c Client) ReleaseReservation(ctx context.Context, id string) (Reservation, error)
func (c Client) Reservations(ctx context.Context, account string) ([]Reservation, error)
func (c Client) RecordConsumption(ctx context.Context, r ConsumptionRequest) (Consumption, bool, error) // bool: true si 201, false si 200
func (c Client) Consumption(ctx context.Context, q ConsumptionQuery) ([]Consumption, error)

type ConsumptionQuery struct {
	Account  string
	From, To *time.Time
	Limit    int // 0 = el valor por omisión del servidor
}
```

**El `409` de una reserva no es un error opaco.** Su cuerpo es un `ReservationResponse` con
`fits: false` (no cabe) o `fits: null` (no se sabe), y para la factoría son decisiones distintas:
la primera es "espera o cambia de cuenta" y la segunda "no despaches". `HoldReservation` devuelve
**el `ReservationResponse` decodificado junto con el `*APIError`** de código 409, de modo que
`errors.As` siga funcionando y `resp.Fits` distinga los dos casos sin reparsear el cuerpo.

Reglas: cada método valida con el `Validate()` que ya existe **antes** de enviar, y una petición
inválida no sale; el `id` va escapado en la ruta; `From` y `To` se serializan en RFC 3339 UTC.

**Aceptación**:

1. Los cinco métodos, cada uno probado contra los handlers reales de `cmd/aisched` (no contra un
   servidor escrito a mano), con su caso de éxito y su caso de error.
2. `409` de reserva con `fits: false` y con `fits: null`: el error es `*APIError` con `Code ==
   409` **y** el `ReservationResponse` trae `Fits` con el valor correcto en cada caso.
3. `RecordConsumption` dos veces con la misma clave: `true` y luego `false`, y el mismo `ID`.
4. Un `409` de consumo sobre una reserva cerrada y un `404` de cuenta desconocida llegan como
   `*APIError` con su código.
5. Una petición que no pasa `Validate()` no llega al servidor: verificado con un transporte que
   falla si se le llama.
6. `api/v1` sigue sin importar nada de `internal/` (`TestPublicContractImports`); `make check` en
   verde y `gofmt` limpio.

Fuera de alcance: renovar reservas (`P-12`), `/v1/meta` (`P-5`), cambiar el `DefaultTimeout`.

#### S-7b · La capa `/v1` a `internal/server` · hecha · Codex

Refactorización **sin cambio de comportamiento** que prepara `S-7c` (ADR-007). Hoy el servidor
vive en `package main` y nada fuera de `cmd/aisched` puede montarlo.

Cambios:

1. `planServer`, sus handlers (`serve.go` y `serve_*.go`), `accountPlan`, `windowPoints` y
   `redemptionProvenance` pasan a `internal/server`, con los nombres exportados que hagan falta.
   `cmd/aisched` (`serve`, `plan`, `notify`) los usa desde ahí.
2. La web estática, que hoy está embebida en `cmd/aisched/web`, entra al servidor como `fs.FS`
   inyectado desde `cmd/aisched`. No se mueve el `embed`.
3. Se separa la **parte pura** de `buildPlansWithStore`: la que va de cuenta, muestras
   observadas, calibración y reloj a un `AccountPlan`, motor incluido, **sin** colectores ni red.
   `cmd/aisched` la llama tras recoger; `S-7c` la llamará con un estado de prueba. Sin esta
   separación, el doble tendría que construir el plan a mano, que es la reimplementación que
   ADR-007 descarta.
4. `internal/server` **no importa** `internal/collect`, `cobra`, `os/exec` ni nada que lea
   credenciales o la configuración del usuario. Una prueba de importaciones lo fija, como
   `TestPublicContractImports`.

**Aceptación**:

1. **Antes de mover nada**, capturar con un estado fijo y reloj fijo el JSON de `/api/plan` y de
   las seis rutas `GET` de `/v1` (`accounts`, `capacity`, `resets`, `risk`, `reservations` y
   `consumption`) más `POST /v1/fit`, que es de lectura, y la salida de texto de `plan` y
   `status`. El estado fijo incluye una reserva viva y un consumo registrado, para que
   `reservations`, `consumption` y el descuento en `capacity` y `fit` no se capturen vacíos.
   Tras la refactorización, todas idénticas byte a byte. La captura se queda como prueba de
   regresión. *(Corregido el 2026-12-09 a pregunta de Codex: decía "cinco rutas de lectura" y
   el enrutador tiene seis `GET` más `fit`.)*
2. Todas las pruebas existentes pasan, movidas con el código que prueban y sin debilitar ninguna
   aserción.
3. La prueba de importaciones del punto 4.
4. `aisched serve` arranca y sirve la web y `/v1` igual que antes; verificación manual de
   Claude en la revisión.
5. `make check` en verde y `gofmt` limpio.

Fuera de alcance: cualquier cambio de comportamiento, rutas nuevas, y renombrar campos JSON.

#### Revisión de `S-7a` y `S-7b` del 2026-12-09 · Claude

Los criterios de las dos pasan. `make check` en verde fuera del sandbox, con las dos pruebas de
sockets que Codex no pudo ejecutar incluidas y sin ningún `SKIP`; `gofmt` limpio; `-race
-count=3` limpio en `internal/server` y `api/v1`.

**La referencia de `S-7b` es de verdad anterior al traslado.** Como la captura entró en el
mismo commit que la refactorización, el historial no lo demuestra por sí solo. Lo comprobé
ejecutando `TestServerExtractionRegression` y sus diez ficheros sobre el árbol de `df078e5`,
anterior al traslado, con un adaptador de diez líneas para el constructor antiguo: **pasa**. Las
diez salidas son idénticas byte a byte con el código antiguo y con el nuevo, y la reserva viva
y el consumo registrado están en el estado capturado, así que el descuento en `capacity` y
`fit` queda fijado.

**Verificación manual del criterio 4 de `S-7b`**, con el binario nuevo en `127.0.0.1:8743`
sobre una copia de la base: la web y las ocho rutas de lectura dan `200`; las tres cuentas
reales responden `auth_status: ok` con su `since`; una reserva de 1 punto sobre
`personal-codex` da `201` con `fits: true`, `held_points` pasa de 0 a 1 y vuelve a 0 tras el
`DELETE`, que responde `200` las dos veces.

**Pruebas**: 168 funciones antes del traslado y 170 después. `internal/server` no importa
`internal/collect`, `cobra` ni `os/exec`; la única llegada transitiva a `os/exec` es la de
`modernc.org/libc`, el controlador de SQLite, que es inevitable y no ejecuta nada nuestro.

**`S-7a`**: el `409` de reserva devuelve el `ReservationResponse` decodificado junto con el
`*APIError`, y la prueba distingue `fits: false` de `fits: null` contra los handlers reales.
Un detalle que hizo bien sin que se pidiera: un `id` igual a `.` o `..` se escapa como `%2E`,
porque `PathEscape` no lo hace y el enrutador normalizaría la ruta a otro recurso.

**Nota menor, no bloqueante**: `ReleaseReservation("")` no valida y llega al enrutador como
`DELETE /v1/reservations/`, que no es la ruta de una reserva. El servidor lo rechaza, así que no
hay daño, pero el resto del cliente valida antes de enviar. Se puede recoger en `S-7c` si toca
el cliente.

#### S-7c · `api/v1/v1test` y batería de integración · hecha · Codex

Paquete público que monta **el servidor real** de `internal/server` sobre un estado declarado
por la prueba. Es lo que la factoría importa para probar su cliente sin `aisched` en marcha.

```go
func New(t testing.TB, state State) *Server
func (s *Server) Client() v1.Client                 // transporte en memoria: sin sockets
func (s *Server) Start() v1.Client                  // httptest en loopback, para quien quiera sockets
func (s *Server) Now() time.Time
func (s *Server) Advance(d time.Duration)           // mueve el reloj del servidor
func (s *Server) Update(change func(*State))        // cambia la cuota a mitad de prueba e invalida el caché
```

`State` declara por cuenta lo que hace falta para que las nueve rutas tengan contenido: id,
proveedor, política (`maximize` o `mixed` con su reserva semanal), ventanas de sesión y semanal
(uso, `resets_at`, iniciada o no, procedencia), puntos por ventana (configurados, calibrados con
intervalo, o semilla heredada), inventario de reinicios, y estado de autenticación inicial. Se
declara **en tipos públicos** de `api/v1` siempre que existan, y entra al servidor por la parte
pura separada en `S-7b`.

Los nombres exactos los puede ajustar Codex; lo que no se negocia es esto:

- **Es el servidor real**: mismos handlers, mismo middleware de `Host`, mismo `internal/store`
  sobre una SQLite en `t.TempDir()`, mismo motor para `/v1/risk`. Ninguna respuesta escrita a
  mano.
- **Aislado del equipo**: sin colectores, sin red, sin Llavero, sin leer `$HOME` ni la
  configuración del usuario. Las escrituras pasan el middleware de loopback porque el transporte
  en memoria pone `Host: 127.0.0.1`.
- **El reloj manda en la caducidad**: `Advance` más allá del TTL hace que la reserva deje de
  estar activa, como en producción, sin ninguna escritura.

**Aceptación**, toda **a través de `v1.Client`**, nunca llamando a los handlers:

1. **Ida y vuelta**: lo declarado en `State` vuelve igual por `/v1/accounts`, `/v1/capacity` y
   `/v1/resets` (uso, `resets_at`, procedencia, inventario, estado de autenticación).
2. Las nueve rutas responden; `/v1/risk` trae un resultado del motor coherente con el estado
   (un reinicio cuya fase previa no cabe sale `no_salvable`).
3. Reserva viva: el margen de `Fit` baja exactamente en sus puntos; `Release` lo devuelve;
   `Release` repetido es idempotente.
4. `409` con `fits: false` y con `fits: null`, distinguidos por el cliente (criterio 2 de
   `S-7a`) y **sin ninguna fila escrita**.
5. TTL acotado a 6 h; tras `Advance` más allá de la caducidad, la reserva no aparece en
   `Reservations` y el margen se recupera.
6. Consumo: `true` y luego `false` con la misma clave; la misma clave en otra cuenta inserta;
   consumir una reserva viva la cierra y libera su retención; sobre una reserva cerrada, `409`
   y ninguna fila.
7. Un estado inicial `required` se sirve con su `since`; una cuenta sin estado sale `unknown`
   con `auth` nulo.
8. Cuenta desconocida: `404` en toda ruta que acepte cuenta.
9. Aislamiento: una prueba con `HOME` apuntando a un directorio vacío pasa igual, y una prueba de
   importaciones falla si `v1test` o lo que importa llega a `internal/collect`.
10. Dos `v1test.New` en la misma prueba no comparten estado.
11. Un `Example` en la documentación del paquete muestra el uso típico de la factoría: reservar,
    consumir citando la reserva y comprobar el margen.
12. `make check` en verde y `gofmt` limpio; `FEATURES.md`, `CHANGELOG.md` y la sección del
    contrato del `README` actualizados.

Fuera de alcance: fixtures doradas (ADR-007 las hace innecesarias), las peticiones `P-1`, `P-2`
y `P-5` a `P-15` de `R-4`, y cualquier cambio de comportamiento del servidor. Si `v1test`
destapa un defecto del servidor, se anota como tarea aparte y no se corrige aquí.

**Qué se comunica a la factoría al cerrar `S-7c`**: sustituir el stub de
`internal/scheduler/aisched` por `api/v1.Client` probado contra `v1test`; la prueba en vivo, si
la quiere, solo con lecturas y activada por una variable de entorno; y que la importación sigue
siendo por `replace` local hasta que haya una versión etiquetada (`P-2`, decisión del usuario).

#### Revisión de `S-7c` del 2026-12-09 · Claude

Los doce criterios pasan. `make check` en verde, `gofmt` limpio, y `-race -count=2` limpio en
`api/v1/v1test`. Fuera del sandbox, `TestStartLoopback` **se ejecuta y pasa**: el servidor
también funciona sobre un socket real, no solo con el transporte en memoria.

**Lo que importaba de ADR-007 se cumple.** `v1test` no tiene ningún handler propio: monta
`server.New(...).Handler()` sobre un `store.Open` en `t.TempDir()` y construye cada plan con
`server.BuildAccountPlan`, la misma función que llama `aisched serve` tras recoger. Comprobé el
único sitio donde podía desviarse: `v1test` pasa siempre la hora del reloj, y producción la
pasa vacía en las cuentas `mixed` o sin muestra. No hay diferencia, porque `BuildAccountPlan`
solo usa la hora en la rama `maximize` con muestra, que es la misma en los dos.
`go list -deps` de `v1test` llega a `api/v1`, `model`, `engine`, `engine/plan`, `store` y
`server`, y a nada más del proyecto: ni colectores, ni configuración.

**Dos cosas que la factoría tiene que saber**, ninguna es un defecto:

- **La autenticación se declara, no se deduce.** La regla de `S-6` de que `required` no se
  pierde por una lectura ambigua vive en la recogida (`cmd/aisched`), no en el servidor. `v1test`
  sirve el estado que se le declara, y con `Update` se puede simular la transición. Para probar
  cómo reacciona la factoría a `required`, basta; para probar la regla de `S-6`, ya están las
  pruebas de `aisched`.
- **El margen recupera los puntos al consumir**, como en producción: en el ejemplo, reservar 4
  deja el margen en 16 y consumir esos 4 lo devuelve a 20, porque el gasto real solo aparece
  cuando el proveedor refresca. Es el hueco de hasta cinco minutos anotado en la revisión de
  `S-5`, y `v1test` lo reproduce fielmente.

**Nota menor, no bloqueante**: el `Example` compila pero **no se ejecuta**, porque no tiene
`// Output:`, y no puede tenerlo: `New` necesita un `testing.TB` y un ejemplo no tiene. Así que
sus aserciones (margen 16 y luego 20) no las comprueba nadie y podrían quedarse desfasadas. El
mismo flujo sí lo cubre `TestConsumptionIdempotencyAndReservation`. Se puede resolver más
adelante con una prueba que ejecute el mismo cuerpo, si el ejemplo llega a cambiar.

### Decisión `P-11` · consumo en puntos, calculado por la factoría · 2026-12-10

**Decidido por el usuario**, entre las dos opciones planteadas: **el contrato no cambia**.
`POST /v1/consumption` sigue exigiendo `points`, en puntos de cuota semanal. La factoría, que
observa tokens y no puntos, calcula los puntos como **la subida del uso semanal** de la cuenta
entre el principio y el final de la tarea, leída en `/v1/capacity`, y la declara con
`confidence: estimated`.

Descartada por ahora: que `aisched` acepte `points: null` con totales de tokens y aprenda la
equivalencia. Cambiaba el contrato justo después de publicar `v0.2.0`, y la equivalencia entre
tokens y puntos no se puede aprender sin datos de consumo etiquetados, que es justo lo que esta
decisión empieza a acumular. **Se reevalúa en la Fase 5b.**

Lo que la factoría tiene que respetar para que el dato no envenene la atribución, que es
append-only y no se corrige:

1. **Nunca un cero en lugar de un desconocido.** Si no pudo leer la capacidad al principio o al
   final, no manda `points: 0`: el evento espera en su registro local hasta tenerla, o no se
   envía.
2. **Uso manual simultáneo.** Si tú usas la misma cuenta mientras corre la tarea, la subida lo
   incluye. La factoría no puede separarlo; por eso va como `estimated` y no como `confirmed`.
3. **Tareas en paralelo sobre la misma cuenta.** La subida de cada una incluye el gasto de las
   demás. La factoría **reparte** la subida entre ellas (por ejemplo, en proporción a sus tokens)
   y no declara la subida entera en cada una, que la contaría varias veces.
4. **Resolución.** El proveedor redondea a enteros y `aisched` refresca cada 5 minutos: una tarea
   que gasta menos de un punto puede verse como 0. Ese 0 es "por debajo de la resolución", no
   "no gastó nada", y va con `confidence: estimated`.

Comunicado a la sesión de la factoría el 2026-12-10.

---

## Fase 3 — Calendario dinámico · lo que falta

Especificado el 2026-12-10, tras cerrar la Fase 6. Lo que queda de la fase es que **la
disponibilidad sea un dato de entrada**. Hoy vive como constantes en `plan.Defaults`
(`internal/engine/plan/sim.go`): de 09:00 a 00:00, dos ventanas al día, hasta tres si hay cuota
en juego, y fines de semana solo entonces. Son los valores que declaraste el 2026-12-03 y siguen
siendo los buenos; lo que falla es que **no se pueden cambiar sin recompilar** y que el motor
los respeta solo a medias.

**El hueco que se ve.** `Params.opens` solo mira la hora a la que se **abre** una ventana, no
cuándo se termina de gastar. Si una ventana acaba a las 21:29, la siguiente se propone a las
21:29 y se planifica hasta las 02:29, fuera de tu franja. Una ventana abierta a las 23:00 solo
tiene una hora de franja, pero el motor cuenta con gastar entera, y eso es capacidad que no
existe.

Dos tareas, en este orden: la primera mueve la disponibilidad a la configuración **sin cambiar
nada** de lo que sale; la segunda cambia el comportamiento. Separadas, porque mezclar una
refactorización con un cambio de resultado impide saber cuál de las dos movió una cifra.

### F3-1 · Disponibilidad en la configuración · hecha · Codex

Nueva sección opcional en `config.toml`:

```toml
[availability]
# Hora local. Una o varias franjas por día; "24:00" es medianoche. Una franja no cruza
# la medianoche.
weekdays = ["09:00-24:00"]        # de lunes a viernes
weekend  = ["09:00-24:00"]        # sábado y domingo
weekend_mode = "at_risk"          # "always" | "at_risk" | "never"
windows_per_day = 2               # ritmo normal
max_windows_per_day = 3           # techo cuando hay cuota en juego
# Opcional, por día, sustituye a weekdays o weekend ese día:
# friday = ["09:00-14:00", "16:00-21:00"]
```

`weekend_mode` conserva lo que ya hace el motor y le pone nombre: `at_risk` usa el fin de
semana solo cuando entre semana no cabe lo que hay que gastar (hoy `Weekends` en `paceWeek` y
`Stretch`); `always` lo trata como un día laborable; `never` no lo usa **nunca**, ni siquiera
con cuota en juego, así que `Stretch` tampoco puede activarlo.

Cambios:

1. El parser de `internal/config` lee la sección y la valida. Errores explícitos que nombran la
   clave: hora mal formada, inicio igual o posterior al final, franjas que se solapan, franja
   que cruza la medianoche, día desconocido, `windows_per_day < 1`, `max_windows_per_day <
   windows_per_day`.
2. `Params` sustituye `DayStart`, `DayEnd` y `Weekends` por las franjas de cada día de la semana
   y el modo de fin de semana. `opens` y todo lo que hoy consulta la franja (`sim.go`,
   `pacing.go`, `weekpace.go`) pasan a preguntar "¿está este instante dentro de una franja de su
   día?" y, para saltar al siguiente hueco, "¿cuándo empieza la siguiente franja?". Con varias
   franjas en un día, el hueco entre ellas no admite ventanas.
3. **Los valores por omisión salen de un único sitio** y son los actuales. Sin sección
   `[availability]`, todo se comporta exactamente igual que hoy.
4. `aisched serve` relee la sección **en cada reconstrucción del plan** (como mucho cada 5
   minutos), sin reiniciar. Si la edición tiene un error, conserva la última disponibilidad
   válida, lo dice en los avisos del plan y **sigue sirviendo**: un error de escritura en la
   configuración no puede tumbar la web. `notify` ya la lee fresca en cada ejecución.
5. La línea "Ritmo: 2 ventanas al día entre 09:00–00:00…" de `aisched plan` describe las
   franjas reales, varias si las hay.

**Aceptación**:

1. **Sin sección `[availability]`, nada cambia**: `TestServerExtractionRegression` y todas las
   pruebas del motor pasan sin tocar sus valores esperados.
2. Con dos franjas (`"09:00-14:00", "16:00-24:00"`), ninguna ventana propuesta se abre entre las
   14:00 y las 16:00, en ningún modo.
3. Un día sobrescrito (`friday`) usa sus franjas y no las de `weekdays`.
4. `weekend_mode`: con `never`, ninguna ventana en sábado ni domingo aunque se vaya a perder
   cuota, y el aviso de puntos perdidos sigue saliendo; con `always`, el fin de semana entra al
   ritmo normal; con `at_risk`, el comportamiento de hoy.
5. Un error por cada caso de validación del cambio 1, con la clave en el mensaje.
6. Recarga en caliente: una prueba de `serve` cambia el fichero entre dos reconstrucciones y el
   plan siguiente usa la franja nueva; un fichero roto conserva la anterior y añade un aviso.
7. Fuera de `plan.Defaults` y de la configuración no quedan horas de disponibilidad en el
   código: ningún `9 * time.Hour` ni `24 * time.Hour` con ese significado.
8. `config.example.toml`, `FEATURES.md`, `README.md`, `README.es.md` y `CHANGELOG.md`
   actualizados. `make check` en verde y `gofmt` limpio.

Fuera de alcance: exponer la disponibilidad por `/v1` (Fase 7), sincronizar calendarios
externos (Fase 7), franjas que crucen la medianoche, y cualquier cambio de resultado (es
`F3-2`).

### F3-2 · Una ventana solo se planifica si cabe gastarla dentro de la franja · hecha · Codex

**La regla**: una ventana nueva solo se propone en un instante desde el que **el tiempo efectivo
de lo que se planifica gastar en ella cabe antes del final de su franja**. Es la distinción del
proyecto entre `capacidad` y `tiempo_efectivo` (`FillTime`, hoy 5 h): una ventana entera
necesita 5 h de franja; si lo planificado en ella es el 40 % de una ventana, necesita 2 h.

Con la franja de 09:00 a 24:00 y ventanas enteras, la última apertura posible es a las 19:00, y
caben exactamente tres ventanas al día, que coincide con tu techo. Hoy el motor acepta abrir
hasta las 23:59.

Cambios:

1. `opens` (o lo que la sustituya en `F3-1`) recibe cuánto se planifica gastar en la ventana y
   exige `apertura + FillTime × fracción ≤ final de la franja`.
2. Clave opcional `fill_time = "5h"` en `[availability]`: es tu ritmo, cuánto tardas en agotar
   una ventana entera. Por omisión, 5 h. Validada: positiva y no mayor que `WindowDuration`.
3. El **último arranque** de un reinicio extraordinario (`latestStart` en `analyze.go`) aplica la
   misma regla: no puede recomendarte empezar a gastar a una hora en la que ya no cabe.
4. La ventana **en curso** no se toca: ya está abierta y la gastas como puedas. La regla es
   para las que el motor propone.

**Aceptación**:

1. Franja de 09:00 a 24:00 y `fill_time` de 5 h: ninguna ventana entera propuesta se abre
   después de las 19:00. Una ventana planificada al 40 % puede abrirse hasta las 22:00, y no
   después.
2. El caso que se vio en la revisión: una ventana que termina a las 21:29 no genera otra a las
   21:29; la siguiente sale al día siguiente a las 09:00, o a las 21:29 solo si lo planificado
   cabe en 2 h 31 min.
3. Con dos franjas, una ventana no se planifica a caballo del hueco entre ellas.
4. `latestStart` nunca cae en una hora desde la que la primera fase del reinicio no cabe dentro
   de una franja.
5. **Contra las tres cuentas reales**, sobre una copia de la base: ninguna ventana propuesta por
   `aisched plan` termina de gastarse fuera de la franja. Se anota en la revisión cuánto cambian
   el rescatable y el perdido de cada cuenta respecto a antes. **Si el perdido sube, es la cifra
   honesta**: antes contaba con horas que no tienes.
6. Las pruebas del motor que fijaban aperturas después de las 19:00 se actualizan, **cada una con
   un comentario que diga por qué cambió el valor esperado**. Ninguna se borra.
7. `FEATURES.md`, `CHANGELOG.md` y `config.example.toml` actualizados. `make check` en verde y
   `gofmt` limpio.

Fuera de alcance: modelar si trabajas tú o la factoría en cada franja (el segundo uso de tu
tiempo, dirigir proyectos, es de la factoría), y calibrar `fill_time` a partir del histórico,
que sería Fase 5.

### Revisión de `F3-1` y `F3-2` del 2026-12-10 · Claude

Las dos pasan. `make check` en verde y `gofmt` limpio.

**`F3-1` no movió ninguna cifra, que era su condición.** Los únicos cambios en pruebas
existentes son renombres mecánicos (`DayEnd` pasa a `Bands[...].End`, `Weekends` a
`WeekendsAvailable()`), sin tocar un solo valor esperado, y `TestServerExtractionRegression`
pasó intacta en ese commit. Las horas de disponibilidad quedan en un único sitio,
`plan.Defaults`.

**`F3-2` cambia cuatro expectativas, todas con su motivo escrito junto a la prueba.** La más
ilustrativa: el rescate de Claude antes del reinicio natural contaba con abrir una ventana a las
22:50; ya no cabe, y lo rescatable baja de 23 a 9,9 puntos mientras lo perdido sube de 46,6 a
59,7. **Es la cifra honesta**: esas 13 horas de diferencia nunca estuvieron disponibles.

**Criterio 5, contra las tres cuentas reales** sobre una copia de la base, con el binario
anterior y el nuevo en la misma lectura: rescatable, perdido, ventanas de hoy y valor de los
reinicios **idénticos** en las tres cuentas. Hoy no había ninguna ventana planificada tarde, así
que la regla no tenía nada que quitar. La única diferencia es la hora límite para empezar a
gastar antes del segundo reinicio de `personal-codex`, que pasa del martes a las 18:59 al martes
a las 09:00: antes contaba con encadenar ventanas abiertas a las 23:59, y ahora la última
ventana entera del día tiene que abrirse a las 19:00.

**Comprobación aparte de `latestStart`.** La búsqueda binaria supone que, si se llega a tiempo
empezando a una hora, también se llega empezando antes. Con franjas, eso ya no es estrictamente
cierto: retrasar un minuto puede hacer que la tercera ventana del día deje de caber. Lo probé con
un caso construido (30 puntos antes del miércoles a las 11:22): las 09:00 y las 13:59 llegan,
las 16:00 no, y la búsqueda devuelve las 14:11, que es correcto, porque la última fracción cabe
como ventana parcial. Además, la búsqueda **solo avanza hacia instantes que sí llegan**, así que
nunca puede recomendar una hora imposible; como mucho, una más temprana de lo necesario. No
bloquea.

**Lo que no cambia en tu instalación**: tu `config.toml` no tiene sección `[availability]`, así
que se usan los valores por omisión, que son los que declaraste el 2026-12-03.

---

## Correcciones del 2026-12-10 · el valor de un reinicio se estaba subestimando

Las dos salieron de una pregunta del usuario a las 04:26 del 2026-12-10, con el reinicio
«One full limit reset (November 2026)» caducando ese mismo día a las 23:00 y la semana recién
reiniciada. `aisched plan` anunciaba «a tu ritmo normal salvas ~37 de 100 puntos». La cuenta a
mano daba entre 55 y 98 según el ritmo, y la diferencia venía de dos sitios distintos.

### C-16 · Techo de ventanas al día ajustable sin editar la configuración · prioridad media · hecha · Codex

`[availability].max_windows_per_day` es el techo de ventanas que una persona puede supervisar en
un día. Por omisión 3, y es el valor bueno **para un día normal**. El día que caduca un reinicio
no es un día normal: ahí el límite que manda es el reloj, no el aguante.

El caso real: el 2026-12-10 la ventana en curso iba de 04:00 a 08:59, así que las cuatro
ventanas 04:00, 09:00, 14:00 y 19:00 caben **sin salirse de la franja** (la de 19:00 acaba a las
23:59, y la primera está ya abierta, que `F3-2` deja fuera de la regla). El motor solo propuso
tres: el techo cortó la de las 19:00, que son 19 puntos de reinicio tirados.

Cambiar el techo en `config.toml` para un día y volverlo a bajar al siguiente es la forma
equivocada: lo que es excepcional queda escrito como permanente, y si se olvida, el motor
planifica el resto del mes con un aguante que el usuario no tiene.

**Cambio**: `--max-windows-per-day <n>` en `plan` y en `notify`, que sustituye el valor de la
configuración **solo en esa ejecución** y para todas las cuentas.

1. Validación igual que la de la clave de configuración: entero, al menos 1, y no menor que
   `windows_per_day` efectivo. El mensaje de error nombra la bandera, no la clave.
2. La línea `Ritmo:` de la salida imprime el valor **efectivo**, para que una captura no sea
   ambigua. Hoy dice «hasta 3 si hay cuota en juego» leyendo la configuración.
3. `serve` no la lleva: la web y la factoría leen el plan nominal. Si hiciera falta por petición,
   es una tarea aparte con su propia decisión sobre el contrato.

**Aceptación**:

1. Reproducción del caso real sobre una copia de la base: con el reloj en el 2026-12-10 a las
   04:26 y `personal-claude`, `--max-windows-per-day 4` propone una cuarta ventana a las 19:00 y
   el valor del reinicio sube; sin la bandera, la salida es **idéntica** a la de hoy.
2. `--max-windows-per-day 3` no cambia nada respecto a no pasarla.
3. `--max-windows-per-day 0` y `--max-windows-per-day x` fallan con un error que nombra la
   bandera y no dejan correr el plan a medias.
4. Una cuarta ventana que **no** quepa en la franja sigue sin proponerse: la bandera sube el
   techo de aguante, no relaja `F3-2`.
5. `FEATURES.md`, `CHANGELOG.md` y la ayuda de los dos comandos actualizados. `make check` en
   verde y `gofmt` limpio.

Fuera de alcance: un techo por día de la semana en la configuración, y calibrar el aguante a
partir del histórico. Las dos son Fase 5.

### C-17 · El valor de un reinicio se muestra al ritmo que el plan recomienda · prioridad media · hecha · Codex

En `internal/engine/plan/pacing.go`, cuando un reinicio sale parcial, el valor que se publica se
sustituye por el del **ritmo normal**:

```go
if !even && c.Value < 100-1e-9 {
    c.partial = true
    if c.Status == Salvable { c.Status = AtRisk }
    c.Value = normal.values[k]   // se descarta schedule.values[k], el del techo
}
```

`schedule.values[k]`, que es lo que se salva apretando hasta el techo, se calcula y se tira. Y el
consejo de `analyze.go` lo imprime como «A tu ritmo normal salvas ~37 de 100 puntos» **mientras
el propio plan está recomendando modo intensivo**. El texto es literalmente cierto y aun así
engaña: da la cifra del ritmo que el motor acaba de descartar, no la del que propone. En el caso
del 2026-12-10 eso es la mitad del reinicio.

**Cambio**:

1. `Credit` gana `ValueAtCeiling float64` (`json:"value_at_ceiling"`): lo que se salva al ritmo
   del techo. `Value` **no cambia de significado** — sigue siendo la cifra conservadora del ritmo
   normal, porque está en el contrato público (`api/v1/types.go`, `Value` en `Reset`, `Credit` y
   `Risk`) y la factoría ya la lee.
2. El consejo da las dos: «Apretando salvas ~73 de 100 puntos del reinicio «…»; a tu ritmo
   normal, ~37.» Cuando las dos coinciden, una sola frase, como hoy.
3. La app de barra de menús (`desktop/macos/main.swift`, `creditLine`) usa `value_at_ceiling`
   para el «rinde el X %», porque el panel muestra el plan recomendado.
4. `Status` no se toca: ya se deriva del valor del techo, antes de la sustitución.

**Aceptación**:

1. Una prueba del motor con un reinicio que caduca el mismo día y techo de 3 ventanas comprueba
   `ValueAtCeiling > Value` y que el consejo trae las dos cifras.
2. Cuando el reparto equilibrado llega al 100 % (`even`), `ValueAtCeiling == Value` y el consejo
   no cambia respecto a hoy.
3. **Los ficheros dorados de `api/v1/v1test` no cambian en el campo `value`.** Si cambia, el
   contrato se movió y la tarea está mal hecha. El campo nuevo sí aparece.
4. Reproducción del caso real sobre una copia de la base: `personal-claude` el 2026-12-10,
   las dos cifras en la salida y la del techo por encima de 37.
5. `FEATURES.md` y `CHANGELOG.md` actualizados. `make check` en verde y `gofmt` limpio.

Fuera de alcance: cambiar qué ritmo recomienda el motor, y tocar `redeemValue`. La valoración no
está mal; lo que estaba mal es cuál de las dos se enseña.

---

## Correcciones del 2026-12-10 · la web esconde lo urgente

Las dos salen de usar la web con datos reales el 2026-12-10, con dos reinicios cerca: uno de
`personal-claude` que caduca ese día a las 23:00 y uno de `personal-codex` el sábado.

### C-18 · La vista de mes se puede leer sin el tooltip del navegador · prioridad media · hecha

En la vista de mes cada día es una fila de puntos (`.month-dot`, `cmd/aisched/web/index.html`).
La información existe —cada punto lleva `title=` con la hora y los puntos, y el `+N` lleva el
resto separado por saltos de línea—, pero solo se ve con el tooltip nativo: tarda, no se puede
fijar, no se lee en táctil y los saltos de línea del `+N` se ven mal.

**Cambio**: un día del mes se puede **abrir**. Al pulsarlo se despliega el detalle de ese día con
las mismas filas que la vista de dos semanas (horas, puntos, marcadores y caducidades). Se cierra
con `Esc`, pulsando fuera o pulsando otra vez el mismo día.

1. El día es un control de verdad: foco con teclado, se abre con `Enter` y con `Espacio`,
   `aria-expanded` en el elemento y el detalle asociado por `id`.
2. Los `title` se quedan. El detalle añade, no sustituye: quien ya use el tooltip no pierde nada.
3. La rejilla **no cambia de alto** con el detalle cerrado. El detalle se abre debajo de la
   semana, no dentro de la celda, para no descolocar el calendario.
4. Un día sin nada planificado no es un control y no se abre.

**Aceptación**:

1. Con los datos reales del 2026-12-10, abrir un día con ventanas muestra sus horas y puntos, y
   coinciden **exactamente** con los de la vista de dos semanas para ese día.
2. Teclado solo: se llega al día, se abre, se cierra con `Esc` y el foco vuelve al día.
3. Cerrado todo, la altura de la rejilla es la misma que antes del cambio.
4. Ningún endpoint nuevo y ningún campo nuevo en el JSON: solo se pinta lo que ya llega.
5. Las dos vistas y los dos modos (`Canjeando reinicios` y `Sin canjear`) siguen funcionando, y
   `TestServerExtractionRegression` pasa intacta.

### C-19 · Los reinicios en riesgo se ven arriba, en una franja plegable · prioridad media · hecha

`<h2>Reinicios extraordinarios</h2>` está por debajo del calendario. El 2026-12-10, con un
reinicio caducando ese mismo día a las 23:00, **había que bajar para enterarse**. Es justo el
dato que el proyecto existe para no perder.

**Cambio**: una franja encima del calendario que solo aparece cuando hay algo que decir.

1. Se muestra una línea por cuenta con algún reinicio en estado `en_riesgo`, o cuyo
   `useful_expiry` caiga dentro de las próximas 72 h. Cada línea dice la cuenta, cuándo hay que
   canjear y cuántos puntos hay en juego.
2. **Sin reinicios en riesgo no se renderiza nada.** Ni franja vacía ni «todo en orden»: una
   franja que siempre está deja de leerse.
3. Plegable. El estado se recuerda entre recargas en `localStorage`, por instalación. Plegada
   deja una línea con el recuento («2 reinicios en riesgo»).
4. Las cifras conservan su etiqueta de confianza, igual que en el resto de la página. Un valor
   estimado no se enseña como confirmado, y `unknown` no se pinta como cero.
5. Los estados y los colores salen de `STATUS`, que ya existe. No se inventa una escala nueva.

**Aceptación**:

1. Con los datos reales del 2026-12-10, la franja sale con las dos cuentas (`personal-claude`
   hoy a las 23:00 y `personal-codex` el sábado) **sin hacer scroll** en una ventana de 900 px
   de alto.
2. Con un estado sin reinicios en riesgo, no hay franja y la página no deja hueco.
3. Plegar, recargar y seguir plegada. Desplegar, recargar y seguir desplegada.
4. Un reinicio `no_salvable` no entra en la franja: ya no hay decisión que tomar.
5. La sección `Reinicios extraordinarios` de abajo **se queda como está**. La franja es un
   atajo, no un sustituto.
6. Ningún endpoint nuevo. `make check` en verde.

Fuera de alcance de las dos: cambiar el aspecto general de la página, y tocar la app de barra de
menús, que tiene su propio panel.

---

### C-20 · La tarjeta de cuenta se lee por partes, no como un párrafo · prioridad media · hecha

Hoy el consejo de cada cuenta es un párrafo corrido, metido entre el titular en color y el
objetivo del día. Un ejemplo real del 2026-12-10:

> Llegando al 100 % el viernes 11 a las 11:14 canjeas el reinicio antes del sábado 12 a las
> 16:37. Apretando salvas ~55 de 100 puntos del reinicio «Full reset (Weekly + 5 hr)»; a tu
> ritmo normal, ~0.

Son **tres afirmaciones distintas** —cuándo llegas al 100 %, hasta cuándo sirve el canje, y
cuánto rinde— pegadas en una línea. La causa está en el motor, no en la web: `Advice.Why` es una
cadena que `Analyze` va concatenando (`r.Advice.Why += ...`).

**Cambio en el motor** (`internal/engine/plan/analyze.go`):

1. `Advice` gana `Reasons []string`, una afirmación completa por elemento. `advise` las produce
   y `Analyze` **añade** la frase del reinicio como un elemento más, en vez de concatenar.
2. `Why` se mantiene y pasa a ser la unión de `Reasons` separadas por espacio. Así la app de
   barra de menús y la salida de texto siguen funcionando sin tocarlas, con el mismo resultado
   byte a byte que hoy.
3. `Advice` **no está en `api/v1`**: esto no toca el contrato con la factoría. Confirmado.

**Cambio en la web** (`cmd/aisched/web/index.html`):

4. El consejo se pinta como lista, un `Reasons` por línea, con una marca discreta por línea.
   Nada de emoji de color: la página ya tiene su escala de estados (`STATUS`, `SEV`) y meter
   otro vocabulario visual la empeora.
5. **Progreso del día en una sola cifra legible.** Hoy son dos trozos separados («Objetivo de
   hoy · 48 pts» y «· llevas 15 desde las 09:00»). Pasa a leerse `15 / 48 pts`, con la hora de
   inicio como texto secundario. Si `today.done` es nulo **no se escribe un cero**: se escribe
   que no se sabe, que es lo que significa.
6. **Resumen global encima de las tarjetas**: una línea con el objetivo de hoy por cuenta
   («Hoy: 48 personal-codex · 34 cliente-1 · 34 personal-claude»). Es un resumen, no una suma:
   **las cuotas de cuentas distintas no se agregan nunca**, ni aquí ni en ningún sitio.
7. **La franja de reinicios en riesgo se reescribe para que se entienda.** Hoy dice «canjear el
   viernes 11, al llegar al 100 % · 0 de 100 puntos en juego», que no se lee. Pasa a tres
   campos separados y etiquetados: cuándo canjear, qué condición hay que cumplir antes, y
   cuánto salva. Y **usa `value_at_ceiling`**, que ya está en `/api/plan` desde `C-17`: el «0»
   del ejemplo es el valor al ritmo normal, y al ritmo que el plan recomienda son 54.
8. **La línea de procedencia se queda.** Se puede empequeñecer, atenuar o mover al pie de la
   tarjeta, pero no se quita: de dónde sale el dato y cuánto hace que se leyó es una regla del
   proyecto, no decoración. Una cifra sin procedencia no se puede auditar, y la mitad de los
   errores de esta herramienta se han cazado mirando esa línea.

**Aceptación**:

1. Con los datos reales del 2026-12-10, la tarjeta de `personal-codex` muestra las tres
   afirmaciones del ejemplo en **tres líneas distintas**.
2. `Why` sigue produciendo exactamente la misma cadena que antes del cambio: comparación byte a
   byte de la salida de `aisched plan` con el binario anterior y el nuevo, sobre una copia de la
   base y con los colectores en vivo apagados, en ejecuciones seguidas.
3. La app de barra de menús **no se toca** y sigue mostrando el mismo texto.
4. El progreso del día con `today.done` nulo no escribe «0»: escribe que no hay dato.
5. La franja de riesgo del 2026-12-10 enseña 54 para el reinicio de Codex, no 0.
6. El resumen global no suma cuotas de cuentas distintas y desaparece si solo hay una cuenta.
7. La línea de procedencia sigue presente en todas las tarjetas, con fuente y antigüedad.
8. `make check` en verde, `gofmt` limpio y `TestServerExtractionRegression` pasa.

Fuera de alcance: rediseñar el calendario, tocar la app de barra de menús y cambiar qué
aconseja el motor. Solo cambia **cómo se presenta** lo que ya se calcula.

---

### Revisión de `C-18`, `C-19` y `C-20` del 2026-12-10 · Claude

Las tres pasan. `make check` en verde, `gofmt` limpio y `TestServerExtractionRegression`
intacta. Las correcciones que quedan van a `C-22`; ninguna bloquea.

**Cómo se comprobó.** El `<script>` real de `index.html` se ejecutó en node con el JSON real de
`/api/plan` y `TZ=Europe/Madrid`. El criterio 2 de `C-20` se comprobó con dos binarios
compilados desde `git archive` (`8776946` y `HEAD`) sobre copias nuevas de la base, con los
colectores de API apagados por configuración: la salida de texto da el **mismo SHA-1** en cuatro
ejecuciones alternas, y el control antiguo contra antiguo también coincide. No hay un flag que
apague solo los colectores; el aislamiento se hace con un `AISCHED_CONFIG` de pruebas.

**`C-18`.** El día es un `<button>` nativo con `aria-expanded` y `aria-controls`; el detalle sale
de la misma `projectTimeline` que la vista de dos semanas, y con los datos reales los textos del
10, 11 y 12 coinciden con sus `title`. Con los datos reales hay 25 días que se abren y 3 que no.
La altura de la rejilla no cambia por construcción: el detalle está fuera de `.month-week`. Eso
no se ha medido en un navegador.

**`C-19`.** La franja sale con las dos cuentas del ejemplo: Codex el viernes 11 a las 12:09,
salva 54, estimado; y Claude el jueves 10 a las 23:00, salva 52. Además deja fuera el reinicio
`salvable` del día 19. La ventana de 72 h se compara en milisegundos absolutos con límites
inclusivos, sin errores de zona. Todo pasa por `esc()`; no hay inyección.

**El criterio 1 de `C-19` no se pudo verificar y probablemente no se cumple.** La especificación
decía «encima del calendario», y la franja está ahí, pero **debajo de las tarjetas**. Desde
`C-20` las tarjetas son más altas, y con menos de unos 1000 px de ancho se apilan: a 900 px de
alto la franja queda bajo el pliegue. **El error es de la especificación**: «encima del
calendario» no garantizaba lo que el criterio pedía. Se corrige en `C-22`.

**`C-20`.** La tarjeta de `personal-codex` pinta tres líneas. Si `done` es nulo, se lee «sin
dato». La franja enseña 54 (`value_at_ceiling`). El resumen pone «no se suman» y se oculta
cuando solo hay una cuenta. La procedencia está en las tres tarjetas. Hasta se probó a inyectar
`<img onerror>` en `reasons`, y sale escapado. `desktop/` no tiene ningún cambio.

**Defecto de especificación en `C-20`.** Las reglas 1 y 2 chocaban entre sí. «Una afirmación
completa por elemento» no es compatible con que `Why`, la unión de `Reasons`, sea idéntico byte a
byte a la frase antigua. Para cumplir la 2 hubo que partir la frase original por la mitad, y la
primera razón queda sin punto mientras la segunda empieza en minúscula («canjeas el reinicio
antes…»). La implementación es correcta para lo que se pidió. La decisión, que se aplica en
`C-22`, es que **`Why` conserva su texto, `Reasons` pasan a ser frases completas, y `Why` deja
de ser su unión**.

**Fuera de alcance, enviado a investigar.** Hay dos cosas del motor que se ven en los datos reales
y que ninguna de estas tareas introdujo:

- El sábado 12, `personal-codex` tiene dos ventanas que se solapan: de 14:00 a 19:00 y de 16:37 a
  21:37.
- El consejo de `personal-claude` dice «llegando al 100 % el jueves 10 a las 23:00 canjeas el
  reinicio antes del jueves 10 a las 23:00», con dos instantes idénticos.

---

### C-22 · Pulido de `C-18`, `C-19` y `C-20` tras su revisión · prioridad media · hecha

Todo en `cmd/aisched/web/index.html`, salvo el punto 1, que toca
`internal/engine/plan/analyze.go`. **No cambia ningún endpoint ni ningún campo de JSON.**

1. **Las razones son frases completas.** Cada elemento de `Advice.Reasons` empieza en mayúscula y
   termina en punto: «Llegas al 100 % el viernes 11 a las 12:09.» / «El canje sirve hasta el
   sábado 12 a las 16:37.» / «Apretando salvas ~54 de 100 puntos…». **`Why` conserva el texto
   exacto de antes** y deja de construirse como la unión de `Reasons`: la app de barra de menús y
   la salida de texto no deben ver ningún cambio. Esto sustituye la regla 2 de `C-20`.
2. **La franja de reinicios en riesgo sube encima de «Ahora»**, justo después de `.note`. Es lo
   que exigía el criterio 1 de `C-19`.
3. **El repintado no roba el foco.** `load()` repinta cada 60 s, y con `innerHTML` se pierde el
   foco del día del mes o del botón de la franja. Antes de repintar se guarda qué control tenía el
   foco, por `data-day` o por `id`, y después se le devuelve. También se reabre el detalle si
   estaba abierto.
4. **Pulsar fuera cierra el detalle de verdad.** Se cierra con cualquier pulsación fuera del botón
   abierto y de su `#month-detail-*`, aunque caiga dentro del calendario (un día vacío, el resumen
   semanal).
5. **La cabecera de la franja no llama «en riesgo» a lo que no lo está.** Hoy cuenta también los
   `salvable` que caducan en menos de 72 h. Pasa a «N reinicios piden decisión», o separa los dos
   recuentos.
6. **El marcador «Cuota agotada» del mes** aplica el mismo filtro que la vista de dos semanas
   (`!past && !isToday`), para que las dos vistas digan lo mismo del mismo día.
7. **HTML válido en el día del mes**: dentro del `<button>`, los `<div>` pasan a `<span>` con el
   mismo estilo.
8. **Progreso del día con un decimal** cuando lo hecho es menor que 10. Con `num(done, 0)`, 0,4
   sale «0 / 14», que se lee como el cero que `C-20` quería evitar.

**Aceptación**:

1. Con los datos reales, la tarjeta de `personal-codex` muestra tres frases que empiezan en
   mayúscula y terminan en punto.
2. La salida de texto de `aisched plan` es **idéntica byte a byte** a la de `HEAD` antes del
   cambio, con el mismo método que en la revisión de `C-20`: dos binarios, copias nuevas de la
   base, ejecuciones alternas y un control.
3. Hay una prueba en `internal/engine/plan` que recorre las ramas de `advise` y el añadido de
   `Analyze`, y fija para cada una que cada razón es una frase completa y que `Why` no cambia
   respecto al texto actual.
4. A 1440×900, con los datos reales del día de la prueba, la franja se ve sin hacer scroll.
5. Solo con teclado: se abre un día del mes, se espera a un repintado y el foco sigue en ese día,
   con el detalle abierto.
6. `make check` en verde, `gofmt` limpio y `TestServerExtractionRegression` pasa.

Fuera de alcance: los dos comportamientos del motor de la revisión anterior, que esperan a la
investigación.

#### Revisión del 2026-12-10 · Claude

Se acepta y se fusiona. `Why` se construye aparte y solo cambiaba una rama, la de llegar al
100 % y canjear. `advice_test.go` fija los 14 casos: las 8 ramas de `advise`, las variantes y
las dos frases que añade `Analyze`. Los valores esperados salieron de `HEAD` antes del cambio.

La salida de texto es idéntica byte a byte. Se comprobó con dos binarios, ejecuciones alternas
y un control; el SHA-1 coincide en las cuatro salidas de cada pasada.

El JavaScript se probó en node con el JSON real: pasan 22 de 22 comprobaciones, y con el
`index.html` anterior fallan 9.

Sin verificar en un navegador real: el criterio 4 (1440×900 sin scroll) y la gestión del foco
con `preventScroll`. Por el orden de la maquetación, la franja ocupa de unos 110 a 210 px.

---

### C-21 · La calibración descarta casi todo el histórico de las cuentas de Claude · prioridad ALTA · defecto · hecha

Detectado el 2026-12-10 comparando la cifra calibrada con una medición directa.

**El síntoma**: la ventana de 5 h de `personal-claude` del 2026-12-10, de 04:00 a 08:59, es la
observación más limpia que ha dado este proyecto. La semanal se había reiniciado a las 03:59:59
y la sesión a las 04:00, así que las dos partieron de cero en la misma ventana. A las 05:39 la
sesión llegó al 100 % con la semanal en el 13,3 %, y ahí se quedó hasta el cierre.

Una ventana entera son **13,3 puntos**. El motor seguía diciendo **19,1**, un 44 % por encima, y
con `full_windows: 0` pese a que esa ventana fue del 0 al 100.

**La causa**: `comparable` en `internal/engine/plan/calibration.go` exige igualdad **exacta** de
instantes de reinicio entre dos lecturas consecutivas:

```go
!r.weeklyReset.Equal(prev.weeklyReset) ... r.sessionReset.Equal(prev.sessionReset)
```

Y la fuente `claude-api` devuelve `resets_at` con ruido de microsegundos en cada lectura:

```
2026-12-10T07:59:59.607337Z
2026-12-10T07:59:59.718057Z
2026-12-10T08:00:00.066979Z
2026-12-10T08:00:00.422588Z
```

Cuarenta lecturas seguidas, **cuarenta valores distintos**. Todo apunta a que el proveedor
informa un tiempo restante y el colector lo convierte a instante con el reloj local, así que dos
lecturas nunca coinciden al microsegundo.

Resultado: **ningún par `claude-api` → `claude-api` es comparable**, y el mismo ruido hace que
cada muestra genere su propia `windowKey`. Solo contribuyen las pocas muestras de `claude-hud`,
que sí informa un `08:00:00Z` limpio. La calibración de esa cuenta se está haciendo con **64
puntos de sesión observados en una semana** en lugar de varios cientos.

**Alcance, comprobado sobre la base real**:

| Fuente | Valores distintos de `resets_at` en 40 lecturas | Afectada |
|---|---|---|
| `codex-api` | 1 | no |
| `claude-api` | 40 | **sí** |
| `claude-hud` | 1 | no |

Afecta a **las dos cuentas de Claude**. Y explica algo que llevábamos semanas atribuyendo a otra
cosa: la cuenta de cliente no planifica sobre la semilla heredada por falta de histórico, sino
porque **su histórico se está tirando**.

**Cambio**: comparar instantes de reinicio con tolerancia, no por igualdad exacta.

1. Una constante de tolerancia explícita y documentada. Dos minutos es seguro: el ruido
   observado es de menos de un segundo y las ventanas distan 5 h, así que no puede fundir dos
   ventanas distintas.
2. **Un reinicio anticipado tiene que seguir detectándose.** Los anticipados observados mueven
   el instante horas, no segundos, así que la tolerancia no los enmascara. Hay que dejarlo
   fijado con una prueba, porque es el riesgo real del cambio.
3. La agrupación en `windowKey` también se canoniza: una muestra entra en una ventana ya
   conocida si su instante de reinicio cae dentro de la tolerancia, y abre una nueva solo si no
   encaja en ninguna. Redondear a minutos no vale: parte en los límites.
4. No se toca cómo se calcula el ratio ni el intervalo. Solo **qué muestras entran**.

**Aceptación**:

1. Sobre una copia de la base real, la ventana de `personal-claude` del 2026-12-10 de 04:00 a
   08:59 cuenta como **una ventana completa** (`full_windows` ≥ 1) con una sesión acumulada
   cercana a 100, y su ratio sale en torno a **13,3**.
2. La cuenta de cliente deja de estar en «semilla heredada» y pasa a tener calibración propia
   observada.
3. `personal-codex` no cambia: su calibración y su plan salen **idénticos** antes y después,
   comparados en ejecuciones seguidas con una de control.
4. Una prueba con un reinicio anticipado de verdad —el instante se adelanta horas— sigue
   abriendo ventana nueva y no se funde con la anterior.
5. Una prueba con ruido de microsegundos sobre el mismo instante agrupa todas las muestras en
   una sola ventana.
6. El número de ventanas observadas de `personal-claude` sube respecto a las 5 actuales, y el
   intervalo (hoy 14,4–25,8) se estrecha. **Si no se estrecha, hay que decirlo**: significaría
   que la dispersión es real y no ruido de muestreo, y eso cambia la Fase 5b.
7. `make check` en verde y `gofmt` limpio.

Fuera de alcance: cambiar el colector para que normalice `resets_at` al guardar. El histórico es
append-only y lo ya guardado hay que saber leerlo igual; normalizar en la entrada se puede
plantear aparte, pero no sustituye a esto.

#### Resultado sobre la base real

Hecho el 2026-12-10. `resetTolerance = 2 * time.Minute` en `calibration.go`; `comparable` y la
agrupación por ventana usan `sameReset`, y una lectura entra en la primera ventana conocida
cuyos dos reinicios caen dentro de la tolerancia. Pruebas nuevas en
`TestCalibrationResetTolerance`: ruido de microsegundos, ruido que cruza el límite de un minuto,
reinicio de sesión anticipado 3 h, reinicio semanal anticipado 6 h y serie limpia de Codex con
el resultado de la comparación exacta fijado. La prueba existente «cambio de ancla semanal»
movía el ancla un minuto, que ahora es ruido por definición: pasa a moverla
`resetTolerance + 1 s`.

Medido sobre una copia de `aisched.db` (2026-12-10 16:10), sin colectores, con un arnés que
llama a `CalibratePointsPerWindow` y a `server.BuildAccountPlan` con el reloj congelado. La
ejecución de control con el binario anterior sale idéntica byte a byte.

| Cuenta | | Ratio | Intervalo | Ventanas | Completas | Fuente del ratio |
|---|---|---|---|---|---|---|
| `personal-claude` | antes | 19,1 | 14,4–25,8 | 5 | 0 | observada |
| | después | **13,7** | **12,6–14,9** | **16** | 0 | observada |
| `cliente-1` | antes | — | — | 0 | 0 | semilla heredada (13) |
| | después | **16,4** | 13,7–20,4 | 5 | 0 | **observada** |
| `personal-codex` | antes | 15,31 | 14,12–16,61 | 11 | 1 | observada |
| | después | 15,19 | 14,16–16,28 | 10 | 1 | observada |

Contra la aceptación:

1. **No se cumple.** La ventana de 04:00 a 08:59 queda en una ventana (antes solo
   contaba un fragmento de `claude-hud` de 4 puntos de sesión, ratio 25) con **40,9 puntos de sesión y 5,8 semanales, ratio
   14,2**, no completa. Dos causas ajenas a la tolerancia: la primera lectura tras el reinicio
   (03:08:48 UTC) ya marca un 5,5 % de sesión y el par anterior pertenece a la semana vieja, así
   que el tramo 0→5,5 no es observable; y `comparable` exige la misma `source`, de modo que cada
   lectura de `claude-hud` intercalada corta la cadena de `claude-api`. El tramo 49→100 % se
   pierde entero porque las dos fuentes alternan. Ni con una implementación ideal la suma pasaría
   de 94,5, así que `full_windows` seguiría en 0 con la definición actual (`|sesión-100| < 1e-9`).
   Arreglarlo exige decidir cómo se comparan o se eligen fuentes con resolución distinta
   (entero en `claude-hud`, décima en `claude-api`): es una tarea aparte, no se ha tocado.
2. Se cumple: `cliente-1` pasa a calibración observada.
3. **No se cumple, y la premisa era incorrecta.** `codex-api` también tiene ruido: de **1
   segundo** en el reinicio de sesión (13:08:40 frente a 13:08:41), en 82 pares consecutivos de
   sesión y 6 de semana sobre todo el histórico; la muestra de 40 lecturas no lo recogía. La
   diferencia es exactamente ese ruido: la ventana del 2026-12-10 de 08:08 a 09:30 UTC estaba
   partida en dos (10 y 70 puntos de sesión, perdiendo un par de 18) y ahora es una de 98; y dos
   ventanas recuperan un par de 3 puntos cada una. El plan de `personal-codex` solo cambia por el
   ratio (objetivo de hoy 45,3 → 45,2, canje del viernes 12:09 → 12:13); el consejo es el mismo.
4. y 5. Se cumplen con las pruebas citadas.
6. Se cumple: las ventanas de `personal-claude` pasan de 5 a 16 y el intervalo se estrecha de
   14,4–25,8 a 12,6–14,9. La dispersión era ruido de muestreo, no real.
7. `make check` en verde y `gofmt -l .` limpio.

#### Revisión del 2026-12-10 · Claude

**Se acepta y se fusiona.** Los dos criterios que no se cumplen tienen la misma causa: **dos
premisas de la especificación eran falsas**, y la implementación hace lo que había que hacer.

- **Criterio 3.** Suponía que `codex-api` no tenía ruido. Lo tiene: un segundo, y la muestra de
  40 lecturas no lo recogía. Tratar ese ruido igual en los dos proveedores es lo correcto. El
  plan de Codex solo se mueve por el ratio (45,3 → 45,2 puntos hoy, canje 4 minutos más tarde),
  y el consejo no cambia.
- **Criterio 1.** Suponía que la tolerancia bastaba para ver entera la ventana de 04:00 a 08:59.
  No basta, por dos motivos ajenos a esta tarea:
  - el tramo de 0 a 5,5 % no se observó nunca;
  - `comparable` exige la misma `source`, y las lecturas de `claude-hud` intercaladas cortan la
    cadena de `claude-api`.

  Lo segundo pasa a `C-24`.

**El dato que importa**: el intervalo de `personal-claude` pasa de 14,4–25,8 a **12,6–14,9**, y
el ratio, de 19,1 a 13,7. Eso cuadra con los 13,3 medidos a mano. La dispersión era ruido de
muestreo, así que la Fase 5b no tiene que plantearse una dispersión real.

Comprobado en la revisión:

- `sameReset` es simétrica y tiene límites inclusivos.
- La agrupación recorre las ventanas conocidas en orden y no redondea.
- Ni el ratio ni el intervalo han cambiado de fórmula.
- `make check` está en verde después de la fusión.

Corregido al fusionar: el informe nombraba la cuenta de cliente por el nombre de una persona, en
un repositorio público. Pasa a `cliente-1`, como en el resto de la documentación.

---

### C-23 · El consejo de un canje parcial dice que llegas al 100 % cuando no llegas · prioridad ALTA · defecto · hecha

Visto el 2026-12-10 en el plan real de `personal-claude`:

> Llegando al 100 % el jueves 10 a las 23:00 canjeas el reinicio antes del jueves 10 a las
> 23:00.

El reinicio caduca ese día a las 23:00 y el plan prevé llegar al **~52 %**, no al 100 %. La
tercera razón del mismo consejo («salvas ~52 de 100») contradice a la primera. **El plan está
bien**: es `en_riesgo`, `partial = true` y `value = 52,26`. El que miente es el texto, y lo hace
justo en el caso que el proyecto existe para resolver.

**Causa**: en un canje parcial, `analyze.go` (en torno a la línea 157) fija `RedeemAt = exp`
porque el 100 % no se alcanza antes de la caducidad. Después, `advise` (en torno a la línea 530)
lee `RedeemAt` siempre como «el momento de llegar al 100 %».

**Cambio**:

1. Si el canje es parcial, ninguna razón dice «Llegando al 100 %». La razón dice el porcentaje
   previsto en el momento del canje y la hora límite. Por ejemplo: «Llegarás al ~52 %. Canjea
   antes del jueves 10 a las 23:00, aunque no hayas llegado al 100 %.»
2. El consejo nunca presenta como dos momentos distintos («llegas» y «antes de») dos instantes
   iguales.
3. **Margen ante la caducidad.** El plan de un canje parcial deja un margen entre el final del
   gasto previsto y la caducidad declarada. Es una constante documentada de 15 minutos: canjear
   a las 23:00 en punto un reinicio que caduca a las 23:00 no es una recomendación que se pueda
   seguir.
4. En los canjes completos (`value` ≥ 100) el texto no cambia.

**Aceptación**:

1. Hay una prueba con el estado de este caso: ninguna razón contiene «100 %» como llegada, y
   el porcentaje del texto coincide con `value` redondeado.
2. `redeem_at ≤ caducidad − margen` en todos los canjes parciales de la prueba.
3. `plan_test` y `TestServerExtractionRegression` pasan sin tocar ningún valor esperado de un
   canje completo.
4. Si `C-22` ya está fusionada, las razones siguen siendo frases completas. **`Why` sí cambia en
   este caso**: el texto antiguo era falso, y aquí no se exige que salga idéntico.

#### Resultado

Hecho el 2026-12-10.

- **Qué es parcial.** `Credit.early` (sin exportar) marca el canje que se planifica antes de
  llegar al 100 %. No es lo mismo que `partial`, que solo dice que el valor queda por debajo de
  100. El primer reinicio de `personal-codex` llega al 100 % y conserva su texto, que es cierto.
- **Margen.** `partialRedeemMargin = 15 * time.Minute`, en `analyze.go`. Se aplica en dos
  sitios:
  - en la selección, el canje parcial pasa a `RedeemAt = caducidad − margen` (o ahora, si ya
    no queda margen) y el gasto se proyecta solo hasta ese instante;
  - en `projectCreditWeek` (`pacing.go`, unas ocho líneas), el canje parcial deja de gastar en
    `RedeemAt`. La marca sustituye a la igualdad `RedeemAt == DeclaredExpiry`.
- **Sin cambios.** `UsefulExpiry` sigue siendo la caducidad. Las claves de notificación no
  incluyen `RedeemAt`. El aviso «Toca canjearlo ya» antes nunca saltaba en un canje parcial,
  porque `RedeemAt` y `UsefulExpiry` coincidían; ahora salta entre las 22:45 y las 23:00.
- **Consejo.** Dice «Llegarás al ~43 % el jueves 10 a las 22:45.» y después «Canjea antes del
  jueves 10 a las 23:00, aunque no hayas llegado al 100 %.». El porcentaje sale del calendario
  mensual hasta el canje. `Why` es la unión de las razones. Si dos instantes se escriben igual,
  se omite la hora de llegada.
- **Pruebas.** Nueva: `TestPartialRedemptionAdviceTellsTheTruth`, con tres estados (tarde
  real, la misma con «canjear reinicia la semana» y madrugada apretando). Cambian dos valores
  esperados de canjes parciales, justificados junto a la prueba:
  - el texto del caso parcial de `advice_test`;
  - en `TestPlanOverridesDailyCeilingForExpiringReset`, la ventana 19:00–23:00 pasa a
    19:00–22:45 y el valor apretando, de ~72 a ~71.

  Ningún valor de un canje completo cambia. `TestServerExtractionRegression` pasa.
- **Plan real.** Sobre una copia de `aisched.db`, sin colectores:
  - `personal-claude`: de «Llegas al 100 % el jueves 10 a las 23:00» a «Llegarás al ~43 % el
    jueves 10 a las 22:45»; el valor baja de 43,3 a 42,6.
  - `personal-codex`: idéntica, salvo el instante de inicio, igual que en la ejecución de
    control.
- **Fuera de alcance.** La web sigue escribiendo «al llegar al 100 %» junto a `redeem_at`
  (`index.html`, líneas 635 y 711).

#### Revisión del 2026-12-10 · Claude

Se acepta y se fusiona. La marca `early` separa bien dos cosas distintas: llegar al 100 %
y que la caducidad corte antes. `partial` solo dice que el valor es menor que 100. Por eso el
primer reinicio de Codex, que sí llega al 100 %, conserva su texto, que es cierto.

`pacing.go` se tocó en unas 8 líneas. Es el mismo archivo que cambia `C-25`, así que hay que
revisar esa fusión con cuidado. Los dos valores esperados que cambian son de canjes parciales
y llevan su justificación: 15 minutos menos de gasto, ~72 → ~71.

Hay una mejora que no se pidió: el aviso «toca canjearlo ya» nunca saltaba en un canje
parcial, y ahora salta.

Pendiente: el texto de la web que sigue diciendo «al llegar al 100 %» pasa a `C-26`.

---

### C-26 · La web no dice «al llegar al 100 %» en un canje parcial · prioridad media · hecha

`cmd/aisched/web/index.html`, en torno a las líneas 635 y 711, escribe «al llegar al 100 %»
junto a `redeem_at`, también en un canje parcial. Ahí se repite en la web la misma mentira que
`C-23` corrigió en el motor.

**Cambio**: si el canje es parcial, el texto dice el porcentaje previsto y que hay que canjear
antes de la caducidad. El dato ya llega en `advice.reasons`, y si hace falta se usa
`partial` / `value`. No se añade ningún campo al JSON salvo que sea imprescindible; si lo es,
hay que justificarlo.

**Aceptación**:

1. Con un canje parcial, ni la tarjeta ni la franja dicen «100 %» como llegada.
2. En un canje completo el texto no cambia.
3. Hay una prueba de la web, o del arnés de node, con los dos casos.
4. `make check` en verde.

#### Resultado

Hecho el 2026-12-10.

- **Campo nuevo, justificado.** Los campos que ya existían no distinguen «llega al 100 % y
  canjea» de «canjea antes de llegar»:
  - `value < 100` (lo que sería `partial`) también se da en el primer reinicio de
    `personal-codex`, que llega al 100 % el viernes y salva 0 a ritmo normal;
  - `redeem_at` frente a `useful_expiry` no basta: el canje parcial queda 15 minutos antes, o
    en «ahora» si ya no hay margen;
  - `advice.reasons` solo habla del primer reinicio, y solo en una rama del consejo.

  Por eso `Credit.early` pasa a `Credit.Early`, con `json:"early,omitempty"`. Sale solo en
  `/api/plan` y en `plan --format json`, y solo en un canje parcial. `api/v1` no cambia,
  porque `v1.Risk` se construye campo a campo. El golden `api-plan.json` tampoco cambia.
- **Web.** Con `early`:
  - la tabla escribe «…, antes de que caduque, aunque no hayas llegado al 100 %»;
  - la franja escribe «Antes hay que: gastar todo lo posible; no llegarás al 100 % antes de
    que caduque».

  El porcentaje ya está en la misma fila (columna Valor) y en el campo «Salva» de la franja.
  Ese campo usa `value_at_ceiling`, que es la misma cifra que da «Llegarás al ~X %». Sin
  `early`, el HTML generado es idéntico byte a byte al de `HEAD`.
- **Pruebas.** Nueva: `TestCreditJSONMarksEarlyRedemption` (parcial y completo).
- **Arnés de node.** Se ejecutó el `<script>` real con `TZ=Europe/Madrid` y el JSON del
  binario nuevo, sobre una copia de `aisched.db` y sin colectores de API:
  - pasan 7 de 7 comprobaciones;
  - con el `index.html` de `HEAD` fallan las 2 del canje parcial;
  - `personal-claude` (parcial, ~48) ya no dice «100 %» como llegada;
  - `personal-codex` (dos canjes completos, uno con valor 0) conserva el texto.
- `make check` en verde, `gofmt -l .` limpio y `TestServerExtractionRegression` pasa.

#### Revisión del 2026-12-10 · Claude

Se acepta y se fusiona. Exportar `Early` está justificado: ningún campo que ya existiera
distinguía «llega al 100 % y canjea» de «canjea antes de llegar». Además no toca `api/v1` ni el
golden.

Al fusionar se corrigió un texto de la franja: el doble «:» («Antes hay que: gastar lo que dé:
no llegarás…») no se leía bien.

---

### C-24 · La calibración encadena lecturas de fuentes distintas de la misma cuenta · prioridad media · hecha

Sale de la revisión de `C-21`. `comparable` exige que las dos lecturas tengan la misma `source`.
En las cuentas de Claude se alternan `claude-api`, con décimas, y `claude-hud`, con enteros. Cada
cambio de fuente corta la cadena y el consumo de ese tramo se pierde. En la ventana del
2026-12-10, de 04:00 a 08:59, **se perdió entero el tramo del 49 al 100 %**.

**Decisión de diseño**: no se mezclan fuentes dentro de un mismo par. Por cada cuenta y ventana,
**se elige una fuente**: la de más resolución que tenga cobertura, es decir, `claude-api` si
tiene lecturas en esa ventana. Esas lecturas se encadenan saltándose las de la otra fuente.
Mezclar un 49 entero con un 49,6 decimal crea consumos ficticios de ±1 punto en cada salto, y
sumados a lo largo de una semana pesan más que el error que se quiere corregir.

**Aceptación**:

1. Sobre una copia de la base, la ventana de `personal-claude` del 2026-12-10, de 04:00 a 08:59,
   acumula al menos 90 puntos de sesión. El 0→5,5 no se observó y no se inventa.
2. Una prueba con fuentes que se alternan cada lectura da el mismo resultado que la serie de
   `claude-api` sola.
3. Una ventana con solo lecturas de `claude-hud` sigue calibrando con ellas.
4. `personal-codex`, que tiene una sola fuente, sale idéntica a `HEAD`.
5. Se informa del antes y el después del ratio y del intervalo de las dos cuentas de Claude.
6. `make check` en verde.

Pendiente de decidir, **no dentro de esta tarea**: si `full_windows` debe aceptar una ventana
que no se observó desde el 0. Con la definición actual, la ventana más limpia del proyecto no
cuenta como completa.

#### Resultado sobre la base real

Hecho el 2026-12-10. En `calibration.go`, cada fuente guarda su propia lectura anterior y se
encadena saltándose las demás; cada ventana acumula los pares por fuente y al final cuenta solo
la preferida según `collect.CalibrationRank`: `claude-api` (2) antes que `claude-hud` (1), y
`codex-api` (2) antes que `codex-rollout` (1), las dos con enteros pero `codex-api` con cadencia
regular. Una fuente desconocida vale 0 y los empates se deciden por nombre. **Cobertura** es
haber observado consumo en la ventana: una fuente con lecturas pero sin ningún par con consumo
no desplaza a otra que sí lo vio. `resetTolerance` y `sameReset` no cambian. Pruebas nuevas en
`TestCalibrationOneSourcePerWindow`; las dos fallan con `HEAD`.

Corregido tras la revisión: el motor no nombra fuentes. `CalibratePointsPerWindow` recibe el
orden como `plan.SourceRank` (nil = todas iguales, desempate por nombre) y el orden con su
justificación vive en `collect.CalibrationRank`, que pasa `cmd/aisched/learned.go`. Las cifras
de abajo salen idénticas byte a byte tras el cambio.

Medido sobre una copia de `aisched.db` (2026-12-10 16:18), con el arnés de `C-21`
(`CalibratePointsPerWindow` y `server.BuildAccountPlan`, reloj congelado a las 16:20). La
ejecución de control con el binario de `HEAD` sale idéntica byte a byte. El «antes» no coincide
con la tabla de `C-21` porque la copia es posterior.

| Cuenta | | Ratio | Intervalo | Ventanas | Completas |
|---|---|---|---|---|---|
| `personal-claude` | antes | 13,57 | 12,52–14,76 | 17 | 0 |
| | después | **13,27** | **12,34–14,38** | **18** | 0 |
| `cliente-1` | antes | 16,43 | 13,68–20,45 | 5 | 0 |
| | después | 16,43 | 13,68–20,45 | 5 | 0 |
| `personal-codex` | antes | 15,19 | 14,16–16,28 | 10 | 1 |
| | después | 15,38 | 14,36–16,47 | 10 | 1 |

Ventana de `personal-claude` del 2026-12-10 de 04:00 a 08:59: **40,9 → 94,5 puntos de sesión**,
5,8 → 12,8 semanales, ratio 14,2 → 13,5. En las tres cuentas, el resultado nuevo es idéntico al
de calibrar solo con `claude-api` o `codex-api`.

Contra la aceptación:

1. Se cumple: 94,5 puntos de sesión. El 0→5,5 no se inventa. Sigue sin contar como completa:
   es lo que queda pendiente de decidir.
2. y 3. Se cumplen con las pruebas citadas.
4. **No se cumple, y la premisa era incorrecta.** `personal-codex` no tiene una sola fuente:
   tiene 7 muestras de `codex-rollout`, 5 válidas el 2026-12-03 de 02:04 a 02:31 UTC,
   intercaladas con `codex-api` en la ventana que cerraba a las 07:02:20 UTC. Antes cortaban la
   cadena de `codex-api` y esa ventana se calibraba con trozos de las dos fuentes (ratio 12,8);
   ahora cuenta `codex-api` sola desde el 0 de las 01:55 (ratio 15,6). Fuera de ese tramo la
   calibración sale idéntica byte a byte, y con solo `codex-api` también. En el plan:
   objetivo de hoy 45,2 → 45,4, canje del viernes 12:13 → 12:07 y el segundo canje del
   calendario pasa del martes 15 a las 16:55 al miércoles 16 a las 11:30. El consejo solo
   cambia la hora.
5. Se cumple: tabla de arriba. `cliente-1` no cambia: sus lecturas de `claude-hud` no cortaban
   ningún tramo con consumo. El objetivo de hoy de `personal-claude` pasa de 44,4 a 44,1.
6. `make check` en verde y `gofmt -l .` limpio.

#### Revisión del 2026-12-10 · Claude

Se acepta y se fusiona, tras una corrección. La primera versión rompía la regla 2 de
`AGENTS.md`: el motor escribía los nombres de los colectores. El orden de fuentes y su
justificación pasan a `collect.CalibrationRank`, y el motor recibe `plan.SourceRank` como
parámetro. Las cifras salen idénticas byte a byte tras el arreglo.

La decisión de que **cobertura** sea haber observado consumo, y no tener lecturas, es correcta y
se mantiene. Así, una lectura suelta no tapa a la fuente que sí vio el consumo.

**El criterio 4 falló por la especificación**, no por la implementación. Suponía que Codex
tenía una sola fuente, y tiene dos: `codex-api` y `codex-rollout`. La única ventana afectada es
la del 2026-12-03.

**Pendiente de explicar.** El ratio de Codex sube un 1 % y el segundo canje se mueve **casi un
día más tarde**: del martes 15 a las 16:55 al miércoles 16 a las 11:30. Con más puntos por
ventana se llega al 100 % antes, no después, así que la dirección no es la esperada. Puede ser
un salto discreto de las franjas de disponibilidad, pero no está comprobado. `C-25` va a mover
ese mismo calendario: hay que mirarlo en su revisión, no antes.

---

### C-25 · Ventanas solapadas en el reinicio semanal natural · prioridad media · hecha

Visto el 2026-12-10 en el plan de `personal-codex` del sábado 12: hay una ventana de 14:00 a
19:00 y otra de 16:37 a 21:37. A las 16:37 no hay canje: es el **reinicio semanal natural**.

Hoy los puntos no se cuentan dos veces. La ventana de las 14:00 recibe solo lo que cabe hasta las
16:37, porque `sim.go` recorta el reparto en el plazo, pero su `End` no se recorta.

El defecto de fondo es un supuesto que no figura en `RESEARCH.md`. `timeline.go` (líneas 69 y
115) descarta la sesión en curso en el reinicio natural: **da por hecho que el reinicio semanal
natural también reinicia la ventana de 5 h**. Si eso es falso y `FillTime` es menor que la
duración de la ventana, entran **25,5 puntos en una sola ventana de 5 h cuyo tope es 15,3**.
`FillTime` se puede configurar.

**Paso 1, antes de tocar el motor.** Buscar en el histórico real algún reinicio semanal natural
que ocurriera con una sesión empezada, y mirar qué hizo el `resets_at` de la sesión en la lectura
siguiente. Se anota en `RESEARCH.md` §1 con su nivel de confianza. Si el histórico no tiene
ningún caso, se dice, y se toma el supuesto conservador: **no reinicia**.

**Resultado del paso 1 (2026-12-10)**, en `RESEARCH.md` §2.7:

- **Claude no reinicia la sesión** en el reinicio semanal natural. Está confirmado con una
  observación.
- **Codex no tiene casos**, así que se toma el supuesto conservador: tampoco la reinicia.

Por tanto, **el parámetro vale «no reinicia» para los dos proveedores**, y el supuesto actual
de `timeline.go` es falso para Claude.

**Paso 2**:

1. El supuesto se convierte en un parámetro explícito de `Params`, con el valor que salga del
   paso 1.
2. Un tramo cortado por un canje o por un reinicio natural tiene
   `End = min(Start + WindowDuration, corte)`.
3. Si el supuesto es «no reinicia», la ventana siguiente se abre al final de la que está en
   curso, no en el reinicio.

**Aceptación**:

1. Ningún calendario (`calendar`, `calendar_month` ni sus variantes sin canje) tiene dos tramos
   con `siguiente.Start < anterior.End`. Hay una prueba que lo recorre.
2. Con `FillTime` = 3 h, ningún tramo de 5 h de la misma sesión pasa de `PointsPerWindow`.
3. Con `FillTime` = `WindowDuration` y el supuesto «reinicia», el total de puntos del calendario
   de hoy no cambia (±0,01).
4. `RESEARCH.md` recoge el hallazgo con su etiqueta de confianza.

**Resultado del paso 2 (2026-12-10)**:

- `Params.WeeklyResetRestartsSession` (falso por omisión en los dos proveedores) recoge el
  supuesto. Con falso, la ventana abierta antes del reinicio natural sigue hasta su hora: su
  tramo previo acaba en el reinicio, la continuación cuenta en la semana nueva hasta completar
  el tope de la ventana y la siguiente se abre al cerrarse esa. La continuación de una ventana
  planificada solo gasta dentro de las franjas. `project` recorta `End` en el plazo, y el
  calendario y `paceCredits` arrastran la sesión con la misma función (`carrySession`), de modo
  que las semanas de canje ya repartidas también empiezan con la ventana abierta.
- Caso real (`personal-codex`, estado del 10-dic a las 16:10, `FillTime` = 5 h): el sábado 12
  pasa de `09:00–14:00 15,31 · 14:00–19:00 8,03 · 16:37–21:37 15,31` a `09:00–14:00 15,31 ·
  14:00–16:37 8,03 · 16:37–19:00 7,28 · 19:00–00:00 15,31`. Los totales no cambian en ninguna
  cuenta (`personal-codex` 278,96 / 125 / 478,96 / 325; `cliente-1` 184,5 / 184,5 / 384,5 /
  384,5; `personal-claude` 162,66 / 110,40 / 362,66 / 310,40), ni el objetivo ni el consejo de
  hoy. El segundo canje de `personal-codex` se adelanta del martes 15 a las 16:39 al martes 15
  a las 14:16, porque el sábado 12 cabe más trabajo en la semana nueva.
- Aceptación 1: cumple. `TestCalendarSlotsNeverOverlap` recorre los cuatro calendarios del
  caso real y de dos casos sintéticos (reinicio a media franja y sesión vigente que cruza el
  reinicio), con los dos valores del supuesto, `FillTime` de 5 h y 3 h y canje con y sin semana
  nueva. Sin el recorte de `End` falla.
- Aceptación 2: cumple. Con `FillTime` = 3 h, la ventana de las 14:00 del caso real suma 15,31
  (antes 28,69). `TestSessionCapHoldsAcrossNaturalReset` falla con el supuesto antiguo.
- Aceptación 3: cumple. Con el supuesto «reinicia», los totales del caso real coinciden con los
  de antes y el sábado queda `14:00–16:37 · 16:37–21:37`
  (`TestRestartingSessionKeepsCalendarTotals`).
- Aceptación 4: hecha en el paso 1.
- Límite conocido: `rescueCredits` (`analyze.go`) sigue suponiendo una ventana nueva en el
  reinicio natural al elegir la semana de cada canje. Solo elige la semana: el reparto y el
  valor salen de `paceCredits`, que ya arrastra la sesión. Cambiarlo movía el segundo canje de
  `personal-codex` a la semana del 21 con un ratio un 1 % mayor, por el desempate por días
  muertos, así que no se tocó sin una especificación propia.
- `assertDailyWindows` cuenta aperturas, no tramos: la continuación no es otra ventana.

---

#### Revisión del 2026-12-10 · Claude

Se acepta y se fusiona. Cumple los cuatro criterios. El test de solapes falla con 106 solapes si
se quita el recorte de `End`. Con «reinicia», los totales de los cuatro calendarios son
idénticos.

Se fusionó después de `C-23`, que también toca `pacing.go`. Git resolvió el cruce sin conflicto
y `make check` pasa con los dos cambios juntos.

**Se explica el salto del segundo canje de Codex visto en `C-24`.** Es un efecto escalón del
reparto uniforme. Entre +0,1 % y +0,2 % de ratio, 14 ventanas pasan a bastar donde antes hacían
falta 15, y una ventana menos repartida por igual en la semana llega al 100 % más tarde. No es
un error de cálculo. Aun así, que la recomendación se mueva casi un día por un 0,2 % del ratio
es una inestabilidad que conviene mirar en la Fase 5b.

**Límite conocido, pendiente de especificar.** `rescueCredits` sigue suponiendo que se abre una
ventana nueva en el reinicio natural cuando elige la semana de cada canje. Corregirlo cambia la
semana elegida por el desempate de días muertos. Necesita su propia tarea, con casos fijados
antes de tocar nada.

---

### C-27 · Una ventana gastada entera cuenta como completa aunque no se viera el 0 · prioridad baja · hecha · Claude

Es lo que quedó pendiente del criterio 1 de `C-21` y de `C-24`. `full_windows` exigía que la
sesión observada sumara **exactamente** 100 puntos, es decir, haber visto la ventana desde el 0
exacto. Eso casi nunca pasa: la primera lectura tras abrirse una ventana ya marca algo. La
ventana más limpia del proyecto, la de `personal-claude` del 2026-12-10 de 04:00 a 08:59, fue
del 0 al 100, pero se observó del 5,5 al 100 y seguía sin contar como completa.

**Decisión**: una ventana es completa si **llegó al 100 %** y se observó **al menos el 90 %** de
ella. Es la constante `fullWindowMinObserved` en `calibration.go`, documentada. Lo que no se vio
no sesga el ratio, porque lo semanal se mide sobre el mismo tramo observado. Lo único que cambia
es si la ventana se cuenta como completa.

**Alcance**: `full_windows` solo interviene en la regla de confianza, que exige que todas las
ventanas sean completas además de un intervalo de ±1 punto. **Ni el ratio, ni el intervalo, ni el
plan cambian.**

**Pruebas nuevas** en `TestCalibratePointsPerWindow`:
- «completa sin ver el cero», de 5 a 100: cuenta. Falla con el código anterior.
- «llega al 100 pero vista en menos del 90», de 20 a 100: no cuenta.
- «vista desde el cero sin llegar al 100», de 0 a 95: no cuenta.

**Resultado sobre la base real** (copia de la base del 2026-12-10, sobre las 21:10; binario
anterior y nuevo, con una ejecución de control idéntica byte a byte):

| Cuenta | `full_windows` antes → después | Lo demás |
|---|---|---|
| `personal-claude` | 1 → **6** de 19 | ratio 13,31, intervalo 12,41–14,43 y confianza `estimated`, idénticos |
| `cliente-1` | 0 → 0 de 5 | idéntico |
| `personal-codex` | 1 → 1 de 10 | idéntico |

La ventana de 04:00 a 08:59, calibrada sola, pasa de `full_windows: 0` a `1`, con ratio 13,49.
Esto **cierra el criterio 1 de `C-21`**.

La confianza sigue siendo `estimated` en las tres cuentas. Para llegar a `confirmed` harían falta
todas las ventanas completas, y la mayoría son ventanas que no se gastaron enteras. Si eso es
demasiado estricto es una pregunta de la Fase 5b, no de esta tarea.

`make check` en verde y `gofmt` limpio.

---

### C-28 · Un canje congela la cuota publicada hasta el ancla siguiente · prioridad alta · hecha

Contexto obligatorio: `RESEARCH.md` §2.8 y §2.6, y `ADR-008`. **Leer los dos antes de tocar
código**: el criterio está decidido ahí y esta tarea solo lo implementa.

**Defecto.** `Monitor.Record` (`internal/engine/monitor.go`, la guarda de la línea 67) descarta la
muestra entera cuando una ventana baja más de `decreaseTolerance` dentro de la misma ancla de
`resets_at`. Un canje de Claude pone el consumo a cero **sin mover el ancla semanal**, así que
desde el canje toda muestra posterior se descarta y la cuota publicada se queda en la última
lectura previa al canje hasta que cambie el ancla. No es un estado en memoria: cada proceso
reconstruye el ancla replayando el histórico (`cmd/aisched/observations.go`), así que reiniciar
`serve` no lo arregla.

**Caso real que hay que convertir en regresión**, cuenta `personal-claude`, fuente `claude-api`,
horas UTC:

| 2026-12-10 | Sesión | `resets_at` sesión | Semanal | `resets_at` semanal | Inventario |
|---|---|---|---|---|---|
| 20:39:34 | 100 % | 2026-12-11T01:00 | 52,4 % | 2026-12-17T03:00 | 1 |
| 20:44:34 | 1,5 % | 2026-12-11T01:40 | 0 % | 2026-12-17T03:00 | 0 |

Efecto medido el 2026-12-12 a las 04:05 UTC, 1,5 días después: `/v1/capacity` servía
`used_percent` 100 en la sesión con `observed_at` del 2026-12-10T20:39:34Z y un `reset_at` vencido
el 11-dic, mientras el fichero de `claude-hud` daba 4 %. Todas las muestras intermedias llevan
`discard_reason` = `usage decreased in the same window (weekly/all: 52.4% to 0%;
resets_at=2026-12-17T03:00:00Z)`.

**Alcance.** `internal/engine/monitor.go`, `internal/engine/early_reset.go` y
`internal/engine/plan/redeem.go`. No se toca el esquema de la base ni los colectores. El histórico
es append-only (`ADR-006`): no se reescribe nada, el replay vuelve a pasar por el criterio nuevo.

**Implementación**, según `ADR-008`:

1. La guarda acepta la bajada cuando el inventario de reinicios de la misma cuenta y fuente baja
   exactamente en 1 entre la lectura anterior y la de la caída. La evidencia autoriza la caída;
   sigue haciendo falta la lectura de confirmación (ancla compatible, consumo no decreciente) antes
   de publicarla, como en el camino `suspicious` que ya existe.
2. El descarte pasa a ser por ventana: la ventana sospechosa conserva su valor anterior y el resto
   de ventanas de la muestra se publican. El motivo se sigue guardando en la observación.
3. `DetectRedemptions` deja de exigir `before.used >= 90`. El resto de sus condiciones se mantiene,
   incluida la bajada de inventario en 1 y la lectura de confirmación.
4. Un canje de Claude re-ancla la sesión pero **no** la semanal: lo que se compara en la
   confirmación no puede presuponer un ancla semanal nueva.

**Aceptación**:

1. Con la secuencia exacta de la tabla, `Monitor.Record` publica la lectura de las 20:44:34
   (sesión 1,5 %, semanal 0 %) y devuelve motivo vacío tras la confirmación. La prueba falla con el
   código anterior.
2. La misma secuencia con el inventario sin cambios (1 → 1) se sigue descartando con el motivo
   actual. La guarda no se ha debilitado para el resto de los casos.
3. Una muestra cuya semanal es sospechosa y cuya ventana de 5 h es sana publica la ventana de 5 h
   nueva y conserva la semanal anterior, en vez de perder las dos.
4. `DetectRedemptions` devuelve el canje del caso real: `At` dentro del intervalo 20:39:34–20:44:34,
   `WeeklyResetBefore` y `WeeklyResetAfter` iguales a 2026-12-17T03:00, y **`Restarted` falso**. El
   campo dice si el canje reinicia la **semana**, y es lo que el plan consume como
   `RedeemRestartsWeek`: con el ancla intacta no hay semana nueva. Que la sesión sí se re-ancle es
   un hecho aparte (§2.8) que este campo no representa, así que no se añade ninguno para él en esta
   tarea. La rama `anchor.Sub(before.reset).Abs() <= 10*time.Minute` ya devuelve `false`: basta con
   fijarlo en la prueba.
5. Regresión de §2.6: la secuencia del reinicio espontáneo de `personal-codex` del 2026-12-03, con
   el inventario sin cambios, no produce ninguna `Redemption` y no se acepta por la vía nueva.
   Sigue siendo un `early_reset`.
6. Sobre una **copia escribible** de `~/.local/share/aisched/aisched.db` en un directorio
   temporal, apuntada con `AISCHED_DB` y con los dos endpoints de proveedor desactivados,
   `aisched status` para `personal-claude` publica la cuota de la última lectura disponible y no la
   del 2026-12-10T20:39:34Z. El antes/después se anota en esta tarea con el `observed_at` y los
   porcentajes de las dos ejecuciones. «Solo lectura» se refiere a la base **real**, que no se toca:
   `Store.Open` exige `O_RDWR` y abre `BEGIN IMMEDIATE`, así que la copia va en modo `0600`.
7. `make check` en verde, `gofmt` limpio y la cobertura de `internal/engine` no baja.

**Fuera de alcance, no lo arregla esta tarea.** `personal-claude` no tiene credenciales válidas en
el Llavero desde el 2026-12-11T06:07:41Z (`claude-api: invalid Keychain credentials`), así que
ahora mismo solo entra el fallback de `claude-hud`. Es cosa del usuario (`claude auth login`), es
independiente de este defecto y con credenciales válidas la cuota seguiría congelada igual.

**Verificación previa (2026-12-12).** Implementación detenida por dos conflictos en los
criterios de aceptación.

1. Pendiente la regresión del canje confirmado con el ancla semanal intacta.
2. Pendiente la regresión del descarte con inventario sin cambios.
3. Pendiente la regresión de la publicación de la sesión cuando se retiene la semanal.
4. Bloqueado. El criterio exige `Restarted=true` con las dos anclas semanales iguales.
   `DetectRedemptions` devuelve `false` para ese caso y el plan usa ese valor como
   `RedeemRestartsWeek`. Conservar la semántica actual y el ancla fija de `ADR-008`
   requiere esperar `Restarted=false`.
5. Pendiente la regresión del reinicio anticipado de `personal-codex`.
6. Bloqueado. **Antes:** `aisched status --account personal-claude --format json`, con
   ambos endpoints desactivados y la copia en modo `0400`, salió con código 1 y el error
   `open database: check AISCHED_DB permissions`, sin `observed_at` ni porcentajes.
   `Store.Open` exige `O_RDWR` y abre una transacción `BEGIN IMMEDIATE` al iniciar.
   **Después:** pendiente. Falta acordar una vía de verificación compatible con la
   copia de solo lectura y el alcance de la tarea.
7. Línea base verificada. `make check` pasó, `gofmt -l api cmd internal` no listó archivos
   y la cobertura de `internal/engine` fue del 84,0 %. La comparación final queda pendiente.

**Resolución de los dos bloqueos (2026-12-12, Claude).** Las dos objeciones son correctas y los
criterios estaban mal redactados, no el código.

- **Criterio 4**: era un error de la especificación. `Restarted` describe si el canje reinicia la
  **semana**, no la sesión, y el plan lo consume como `RedeemRestartsWeek`. Con el ancla semanal
  intacta el valor correcto es **`false`**, que es lo que ya devuelve `DetectRedemptions`. La
  semántica del campo no se toca. El criterio queda corregido arriba.
- **Criterio 6**: «solo lectura» se refería a la base **real**. La copia es escribible (`0600`) en
  un directorio temporal y se apunta con `AISCHED_DB`, porque `Store.Open` exige `O_RDWR` y abre
  `BEGIN IMMEDIATE`. El criterio queda corregido arriba. Lo que no se admite es ejecutar nada
  contra `~/.local/share/aisched/aisched.db`.

Con eso, los siete criterios son implementables. Sigue adelante.

**Resultado de la implementación (2026-12-12).**

1. Verificado con `TestMonitorConfirmsClaudeRedemptionWithFixedWeeklyAnchor`. La captura
   de las 20:44:34 mantiene la semanal anterior hasta la confirmación de las 20:50:17.
   Tras confirmarla, la sesión queda al 1,5 % y la semanal al 0 %, con motivo vacío.
2. Verificado con `TestMonitorRejectsSameAnchorDropWithoutInventoryEvidence`. El caso
   1 → 1 conserva la semanal al 52,4 % y devuelve el motivo de la guarda monotónica.
3. Verificado con `TestMonitorPublishesHealthySessionWhenWeeklyReadingIsRejected`. La
   sesión pasa al 1,5 % con su fecha nueva y la semanal conserva el 52,4 % y su fecha original.
4. Verificado con `TestDetectClaudeRedemptionBelowNinetyWithFixedWeeklyAnchor`. Detecta
   el canje en el intervalo esperado, con ambas anclas semanales del 17-dic a las 03:00 UTC
   y `Restarted=false`.
5. Verificado con `TestCodexSpontaneousResetRemainsAnEarlyReset`. El caso del 3-dic
   sigue requiriendo confirmación, emite `early_reset` y no genera una `Redemption`.
6. La regresión `TestStatusReplaysLegacyClaudeDiscardAfterRedemption` verifica que
   `status` recupera el canje en el replay sin modificar los descartes ya guardados.
   En la copia local en modo `0600`, con los endpoints apagados y sin snapshot externo,
   las dos ejecuciones de `aisched status --account personal-claude --format json` emitieron
   cuota histórica y registraron 0 muestras. Salieron con código 1 por falta de una fuente
   en vivo. `status` llama `captured_at` al campo de fecha de la observación.

   | Ejecución | Observación publicada (UTC) | Sesión | Semanal |
   |---|---|---|---|
   | Antes | `2026-12-10T20:39:34.035143Z` | 100 % a `2026-12-10T20:39:34.035143Z` | 52,4 % a `2026-12-10T20:39:34.035143Z` |
   | Después | `2026-12-12T04:13:42.88Z` | 9 % a `2026-12-12T04:13:42.88Z` | 26 % a `2026-12-11T17:22:34.156Z` |

   El bloqueo del día 10 desaparece. Queda pendiente decidir si «última lectura disponible»
   se refiere a la última que supera la guarda. Tras registrar un 26 % semanal, `claude-hud`
   baja al 13 % con la misma ancla y sin inventario observado. La guarda conserva el
   26 % y también rechaza el 0 % semanal de la última fila (`2026-12-12T04:18:42.153Z`,
   sin ventana de sesión). Publicar esa fila contradice la protección del criterio 2.
7. `make check` pasó y `gofmt -l api cmd internal` no listó archivos. La cobertura de
   `internal/engine` subió del 84,0 % al 90,1 %.

---

#### Revisión del 2026-12-12 · Claude

**Se acepta.** Los siete criterios se cumplen. Verificado de forma independiente: `make check` en
verde y cobertura de `internal/engine` al **90,1 %**, frente al 84,0 % de la línea base.

Acierto de diseño que no estaba en la especificación y hacía falta: `Record` **reevalúa** el
`discard_reason` ya guardado durante el replay. Sin eso, las 110 muestras descartadas entre el
10-dic y el 12-dic habrían seguido descartadas para siempre y el arreglo no habría recuperado nada
del histórico.

**Criterio 6, respuesta a la pregunta que quedó abierta: sí, «última lectura disponible» es la
última que supera la guarda de cada ventana.** Lo que queda retenido no es un defecto. El 0 %
semanal de la última fila viene de `claude-hud`, que no es una serie temporal ordenable
(`RESEARCH.md` §2.9): la semanal de esa fuente bajó de 26 % a 13 % y a 0 % con la misma ancla y
sin inventario, y eso no se distingue de una escritura vieja de otra sesión. Retener el 26 % es el
comportamiento correcto con la evidencia disponible, y es coherente con el criterio 2. Lo que
devuelve la cuota semanal a su valor real no es el motor, es recuperar la API: `personal-claude`
sigue sin credenciales válidas en el Llavero. La representación de esa limitación va en `C-29`.

**Dos cosas menores, ninguna bloquea la fusión:**

1. `Record` acepta también el motivo `usage decreased in same window (` como ortografía antigua.
   Esa cadena **no existe en el histórico real**: 0 apariciones, frente a 110 de la canónica
   `usage decreased in the same window (`. Es una rama muerta construida sobre un supuesto que no
   se comprobó. Quitarla es una línea.
2. Los comentarios de `monitor.go` que ya estaban en español se tradujeron al inglés, incluida la
   línea de paquete. Lo pidió mi propio encargo, así que no es un desvío suyo, pero el repositorio
   los tenía mezclados y el cambio añade ruido al diff sin aportar nada. Si se vuelve a tocar el
   fichero, se deja como esté.

---

### C-29 · El snapshot de `claude-hud` no se puede ordenar en el tiempo · prioridad media · hecha · Codex

Contexto obligatorio: `RESEARCH.md` §2.9 y la revisión de `C-28`.

**Problema.** El snapshot de `claude-hud` es la última escritura de cualquier sesión de la cuenta,
no una serie de mediciones. Su `updated_at` es la hora de **escritura**, así que dos lecturas
consecutivas pueden venir de sesiones distintas con datos de distinta antigüedad y no hay forma de
ordenarlas. Medido el 11-dic: la semanal de `personal-claude` hizo 0 → 19 → 26 → 13 → 0 % en 39
minutos con la misma ancla.

Hoy el motor trata esas lecturas como si fueran una serie. La guarda monotónica evita publicar la
bajada, que es lo correcto, pero el efecto colateral es que **la cuota semanal se queda retenida
en el máximo que haya escrito cualquier sesión** mientras la API no esté disponible, sin que nada
avise de que el dato está retenido por falta de orden y no por una medición.

**Paso 1, antes de tocar el motor.** Comprobar la hipótesis de §2.9: instrumentar dos sesiones de
Claude Code a la vez sobre la misma cuenta y registrar qué `rate_limits` escribe cada una. El
resultado se anota en §2.9 con su nivel de confianza. Si resulta que todas las sesiones escriben el
mismo valor, el problema es otro y esta tarea se reescribe.

**Paso 2, según lo que salga del paso 1.** Opciones a decidir con el resultado en la mano, no
antes:

- Marcar la ventana semanal de `claude-hud` como no ordenable y exponerla con su propia
  procedencia, en vez de dejarla pasar por el camino de una serie.
- Degradar la confianza de la semanal de `claude-hud` y que el aviso diga que el dato está
  retenido y por qué.
- Pedir a `claude-hud` que escriba la hora de medición y un identificador de sesión. Es una mejora
  en un proyecto de terceros y no se puede dar por hecha.

**Aceptación**:

1. §2.9 recoge el resultado del paso 1 con su etiqueta de confianza.
2. El usuario ve, en la web y en `status`, cuándo la semanal de Claude está retenida por falta de
   orden en la fuente, distinguido de una semanal medida.
3. Ninguna decisión del plan cambia sin que haya una medición que la respalde.
4. `make check` en verde y `gofmt` limpio.

**No entra aquí**: recuperar las credenciales del Llavero de `personal-claude`. Es cosa del
usuario y es lo que de verdad devuelve la fuente ordenable. **Corrección del 2026-12-13**: con las
credenciales de vuelta no basta. La lectura de la API sigue descartada contra el máximo que dejó
`claude-hud`, y eso lo corrige `C-32`.

#### Paso 1 hecho y paso 2 decidido · 2026-12-13 · Claude

**Paso 1, resultado.** Hipótesis CONFIRMADA en vivo, con tres sesiones de la misma cuenta
(`RESEARCH.md` §2.9). Una sesión parada repite los `rate_limits` de su última respuesta cada 5 s, y
`claude-hud` escribe en cuanto el contenido cambia. En 9 minutos el fichero cambió 244 veces y la
semanal bajó de 7 a 6 en 106 de ellas, sin que la API bajara nunca. Los 13, 19 y 26 % del 11-dic
coinciden con la semanal real del 10-dic **antes del canje**. Señal nueva en el histórico,
PROBABLE: una instantánea sin ventana de 5 h viva viene de una sesión parada (93 % de
discrepancias con la API, frente al 10 % de las que la traen).

**Paso 2, decidido en `ADR-010`.** Leerlo antes de tocar código: esta tarea solo lo implementa.

**Qué hay que hacer.**

1. **Instantánea vieja** (`ADR-010` punto 1). Una lectura de `claude-hud` es vieja cuando no trae
   ventana `session/all`, o cuando la trae con `resets_at` en o antes de `captured_at`. Su semanal
   (y cualquier otra ventana que traiga) se guarda tal cual en el histórico, pero `Monitor.Record`
   no la publica ni actualiza con ella `m.anchored`, `m.known` ni `m.pending`. Conserva la ventana
   anterior y anota en la observación un motivo propio, distinto del de la guarda. Por ejemplo:
   `stale claude-hud snapshot (no live session window)`. Como el replay vuelve a pasar el
   histórico, las muestras ya guardadas del 11-dic quedan retenidas sin reescribir nada (`ADR-006`).
   Decidir dónde va la regla (colector, `observations.go` o `Monitor`) con el criterio de que el
   replay la aplique igual que la lectura en vivo.
2. **Confianza por ventana** (`ADR-010` punto 3). `model.Window` pasa a llevar su propia confianza,
   o se deriva de su `Source`, sin cambiar los tres valores del contrato. Toda ventana publicada
   desde `claude-hud` sale como `estimated` en `/v1/capacity` (hoy `serve_v1.go:128` usa la
   confianza de la muestra para todas las ventanas) y en `/api/plan`. Las de `claude-api` siguen
   como `confirmed`. Revisar que `api/v1` y `v1test` acepten la mezcla dentro de una cuenta.
3. **Aviso** (`ADR-010` punto 4). Si la semanal publicada viene de `claude-hud` o está retenida
   por el punto 1, `status` emite un aviso y la tarjeta de la web lo muestra, explicando que la
   fuente no se puede ordenar en el tiempo. Si en esa ancla hay un canje confirmado
   (`DetectRedemptions`), el aviso añade que el valor puede ser anterior al canje.
4. El plan no cambia de fórmula. Una ventana `estimated` sigue contando como hoy; lo que cambia es
   la etiqueta y el aviso. La política ante `unknown` no se toca.

**Aceptación** (sustituye a la de arriba, cuyo criterio 1 ya está cumplido):

1. Test de regresión con la secuencia real anonimizada del 10-11 dic: `claude-api` al 52,4 %, el
   canje a 0 %, la confirmación a 0 %, y después `claude-hud` sin ventana de 5 h al 13, 0, 19, 26,
   13 y 0 %, y `claude-hud` con ventana viva al 1 %, todo con el ancla del 17-dic. Tras cada
   instantánea vieja la semanal publicada sigue en el 0 % y el motivo guardado es el nuevo. Tras
   la del 1 % con ventana viva, publica el 1 %. **Falla con el código actual**, que publica el 26 %.
   Las horas y porcentajes están en `RESEARCH.md` §2.9 y en el histórico (`sqlite3 -readonly`),
   y la fixture va sin identificadores reales, como en `C-28` y `C-32`.
2. Test: una instantánea de `claude-hud` con ventana de 5 h viva se comporta exactamente como hoy,
   guarda incluida (sube si sube y se retiene si baja).
3. Test: una instantánea con la ventana de 5 h vencida (`resets_at` ≤ `captured_at`) cuenta como
   vieja.
4. `GET /v1/capacity` devuelve `confidence: "estimated"` en las ventanas de `claude-hud` y
   `"confirmed"` en las de `claude-api` de la misma cuenta, y el cliente Go de `api/v1` lo parsea.
5. `status` y la web muestran el aviso de semanal no ordenable o retenida, y su variante tras un
   canje. Lo prueba un test de `status` y la prueba de renderizado de `card()`.
6. Los tests de `C-28`, `C-32` y de reinicio anticipado siguen en verde sin cambios.
7. Con el binario de la rama contra una copia escribible del histórico (`AISCHED_DB`, modo `0600`)
   y la API desactivada, `aisched status --account personal-claude` ya no publica el 26 % del
   11-dic en ningún punto del replay. El antes y el después se anotan en esta tarea.
8. `make check` en verde y `gofmt` limpio.

**No entra aquí**: pedir el cambio a `claude-hud` (si se hace, es una propuesta aparte al proyecto
de terceros, que decide el usuario), y cambiar la calibración, que ya solo usa la fuente preferida
por ventana (`C-24`).

Criterio 6 enmendado el 2026-12-13: las precondiciones de los tests de C-32 pasan a usar instantáneas vivas; sus comprobaciones no cambian.

**Replay del criterio 7.** `aisched status --account personal-claude` con
`AISCHED_ALLOW_CLAUDE_API=false` y `AISCHED_DB` apuntando a una copia escribible del histórico en
modo `0600`. Se ejecutaron los dos binarios, el de `b8aefa2` y el de esta rama, sobre los mismos
40 cortes del histórico, desde la primera captura de la tabla hasta la última. La base original se
abrió con `sqlite3 -readonly`. La semanal publicada llegó al 26 % en 34 cortes antes del cambio
y en ninguno después.

| Captura UTC | Semanal de la captura | Antes | Después |
|---|---:|---:|---:|
| 11-dic 11:35:35 | 13 % | 13 % | 0 % retenido |
| 11-dic 16:57:23 | 0 % | 13 % | 0 % retenido |
| 11-dic 17:21:39 | 19 % | 19 % | 0 % retenido |
| 11-dic 17:22:34 | 26 % | 26 % | 0 % retenido |
| 11-dic 17:27:33 | 13 % | 26 % | 0 % retenido |
| 11-dic 17:32:49 | 13 % | 26 % | 0 % retenido |
| 11-dic 17:36:24 | 0 % | 26 % | 0 % retenido |
| 11-dic 17:38:52 (sesión viva) | 0 % | 26 % | 0 % estimado |
| 12-dic 02:56:56 (sesión viva) | 1 % | 26 % | 1 % estimado |

#### Revisión del 2026-12-13 · Claude

**Se acepta.** Commit `7601edf`. Los ocho criterios se cumplen, con la enmienda del 6. Verificado de
forma independiente: `go test ./...` en verde, `gofmt` limpio y cobertura de `internal/engine` al
**92,1 %**, frente al 90,9 % que dejó `C-32`. Con la API activa, el binario de la rama publica la
cuenta personal igual que antes: semanal de `claude-api`, `confirmed` y sin aviso.

- La regla está en `Monitor.Record`, antes de la guarda y del inventario, así que la lectura en vivo
  y el replay la aplican igual. Una instantánea vieja retiene **todas** sus ventanas, no solo la
  semanal, que es lo correcto: su ventana de 5 h también es de la sesión parada.
- La confianza por ventana se calcula al construir el plan y no se guarda en el histórico.
- El aviso tras un canje se apoya en `DetectRedemptions` sobre el histórico completo en cada
  `status`. Con unas 7 000 muestras no se nota. Si el histórico crece mucho, es el primer sitio que
  mirar.

Un detalle menor, que no bloquea: `WeeklyHUDRetained` se limpia solo cuando se acepta una semanal
nueva. Si después de una instantánea vieja la guarda descarta una semanal por otra razón, el aviso
seguirá atribuyendo la retención a `claude-hud`. El valor publicado es el correcto; solo el motivo
del aviso queda impreciso.

---


## Correcciones del 2026-12-13 · la cuenta personal llevaba tres días congelada

Diagnóstico del 2026-12-13 sobre `personal-claude`: `claude-api` sin credenciales válidas desde
el 2026-12-11T06:07:41Z, el fallback de `claude-hud` descartado por la guarda monotónica —lo que
ya cubren `C-28` y `C-29`— y la cuota publicada congelada en la captura del 2026-12-10T20:39:34Z.
`C-30` y `C-31` son lo que impidió verlo antes: el estado de autenticación mentía y no había forma
de saber qué build estaba sirviendo.

Seguimiento del mismo día: las credenciales de `claude-api` volvieron hacia las 16:54 UTC, y la
semanal **siguió congelada** incluso con `C-28` aplicada, porque la guarda compara la lectura de la
API con el 26 % que dejó `claude-hud` el 11-dic. Eso es `C-32`, la única de las cuatro que
bloquea que la cuenta personal vuelva a funcionar.

### C-30 · `auth_status` sigue en `ok` con credenciales inválidas · prioridad alta · hecha · Codex

Contexto obligatorio: `cmd/aisched/auth.go`, `internal/collect/claude_api.go` y `internal/store/auth.go`.

**Problema.** Cuando el Llavero devuelve credenciales que no parsean o traen `accessToken` vacío,
`internal/collect/claude_api.go:92` devuelve `unavailable("claude-api", "invalid Keychain
credentials", …)`, no un `*AuthError`. `observeAuth` (`cmd/aisched/auth.go:15`) solo registra un
`AuthEvent` cuando `result.AuthError != nil` o cuando hay `AuthSample`, así que ante este fallo no
se registra nada y `LatestAuth` sigue devolviendo el último `ok`. El resultado es que la cuenta
aparece autenticada mientras la recogida lleva días fallando.

**Evidencia medida el 2026-12-13.** `personal-claude` publica en `GET /v1/accounts`
`"auth_status":"ok"` con `"since":"2026-12-10T11:32:17.301048Z"`, mientras `aisched status
--account personal-claude` emite el aviso `claude-api: invalid Keychain credentials; run env -u
CLAUDE_CONFIG_DIR claude auth login` desde el 2026-12-11T06:07:41Z. La misma lectura publica
sesión al 100 % y semanal al 52,4 % con `observed_at` del 2026-12-10T20:39:34Z.

**Qué hay que hacer.** Que un fallo de credenciales inválidas sea un fallo de autenticación, no una
fuente no disponible:

1. En `claude_api.go`, devolver `&AuthError{Source: "claude-api"}` (reason `invalid_token`) cuando
   el JSON de credenciales no parsea o `claudeAiOauth.accessToken` viene vacío. El caso de
   `Keychain credentials unavailable` —el Llavero no deja leer— se queda como está: no es prueba de
   que el token sea inválido.
2. Revisar el mismo criterio en el camino equivalente de Codex antes de tocarlo: si allí se
   distingue igual, dejarlo; si no, anotarlo y no cambiarlo en esta tarea.
3. Comprobar que `internal/collect/resolver.go:53` propaga el `*AuthError` del colector de Claude a
   `Result.AuthError` sin perder la causa, y que el aviso para el usuario sigue incluyendo el
   comando de login con su `CLAUDE_CONFIG_DIR` resuelto.

**Aceptación**:

1. Con credenciales ilegibles por token vacío o JSON corrupto, `GET /v1/accounts` devuelve
   `auth_status: "required"` con `reason: "invalid_token"` y el `observed_at` de la detección.
2. La web muestra esa cuenta como pendiente de login, no como sana, y enseña el comando de login.
3. Cuando el Llavero no se puede leer (`Keychain credentials unavailable`), `auth_status` **no**
   pasa a `required`: sigue siendo una fuente no disponible.
4. Tras un login válido, el siguiente ciclo vuelve a registrar `ok` y el estado se recupera solo.
5. Test que cubra las tres transiciones: `ok` → `required/invalid_token` → `ok`.
6. `make check` en verde y `gofmt` limpio.

**No entra aquí**: la guarda monotónica que retiene la cuota publicada (eso es `C-28` y `C-29`), ni
recuperar las credenciales de `personal-claude`, que es cosa del usuario.

#### Revisión del 2026-12-13 · Claude

**Se acepta.** Commit `8091d05`. Los seis criterios se cumplen y los cubre
`TestClaudeKeychainAuthTransitions`, que recorre `ok` → `required/invalid_token` → `ok` con el
colector real sobre un transporte de prueba, y también el caso de Llavero ilegible, que se queda
en `ok`. El cambio es el mínimo: credenciales que no parsean o con token vacío devuelven
`*AuthError`, y el resolver conserva el comando de login con el `CLAUDE_CONFIG_DIR` resuelto. La
web muestra «Inicio de sesión pendiente» con el comando, a partir del nuevo campo `auth_required`
de `/api/plan`. El colector de Codex no se tocó: sus fallos de credenciales siguen siendo fuente no
disponible. Queda anotado, como pedía el punto 2.

Verificado de forma independiente: `go test ./...` en verde y `gofmt` limpio.

---

### C-31 · No hay forma de saber qué build está sirviendo · prioridad media · hecha · Codex

**Problema.** El binario instalado en `~/.local/bin/aisched` y el proceso `aisched serve` que
atiende la web pueden quedarse por detrás de `main` indefinidamente sin que nada lo indique.
`aisched` no tiene ni `version` ni `--version`, la web no publica ninguna referencia del build y
`make install` no reinicia el agente de `serve`, así que tras un `make install` el proceso viejo
sigue en marcha hasta el siguiente arranque de sesión.

**Evidencia medida el 2026-12-13.** El binario instalado es del 2026-12-10 21:13 y el `serve` en
marcha arrancó con él, 30 commits por detrás de `main` —entre ellos las correcciones `C-25`, `C-26`
y `C-27`—. Al diagnosticar el congelado de `personal-claude` hubo que deducir la versión por la
fecha del fichero.

**Qué hay que hacer.**

1. Sellar el build: `make install` y `make build` pasan commit y fecha por `-ldflags -X`, con un
   valor por omisión legible (`dev`) cuando se compila sin ellos.
2. Añadir `aisched version`, que imprime commit, fecha de build y si el árbol estaba sucio.
3. Publicar lo mismo en la API, en un endpoint propio de solo lectura, y enseñarlo en el pie de la
   web para poder comparar de un vistazo lo que sirve el proceso con lo que hay compilado.
4. `make install-agents` ya reinicia los agentes; que `make install` avise por salida estándar de
   que el `serve` en marcha sigue siendo el anterior y de cómo reiniciarlo.

**Aceptación**:

1. `aisched version` imprime commit, fecha y estado del árbol, y funciona también en un binario
   compilado sin `ldflags`, sin reventar.
2. El endpoint y el pie de la web devuelven esos mismos datos del proceso que está respondiendo.
3. Tras `make install` con el `serve` antiguo en marcha, la salida dice que hay que reiniciarlo.
4. Ninguna ruta nueva acepta escritura ni expone nada que no sea la identificación del build.
5. `make check` en verde y `gofmt` limpio.

**No entra aquí**: comprobaciones de actualización contra la red, y cualquier reinicio automático
de los agentes de `launchd` sin que el usuario lo pida.

#### Revisión del 2026-12-13 · Claude

**Se acepta.** Commit `2ddac31`. Los cinco criterios se cumplen. Verificado de forma independiente:
un binario sin `ldflags` imprime `commit=dev build_date=dev tree=unknown`, y uno sellado imprime
su commit. `TestBuildVersionMatchesCLIAndWebFooter` compara la CLI con `GET /v1/version`, y
`TestBuildVersionRejectsWrites` exige 405 para las escrituras.

Dos detalles menores, ninguno bloquea:

1. El aviso de `make install` se imprime siempre, haya o no un `serve` en marcha. Cumple el
   criterio tal como está escrito, pero comprobar si el proceso existe lo haría más útil.
2. `/v1/version` vive bajo `/v1` sin formar parte del contrato público de `api/v1`. Para un dato
   de diagnóstico es aceptable. Si la factoría llega a necesitarlo, habría que añadirlo al
   contrato en una tarea aparte.

---

### C-32 · La API vuelve y la guarda la descarta contra un máximo de `claude-hud` · prioridad ALTA · defecto · hecha · Codex

Contexto obligatorio: `ADR-009` y `ADR-008` en `ARCHITECTURE.md`, y `RESEARCH.md` §2.9. **Leer
`ADR-009` antes de tocar código**: el criterio está decidido ahí y esta tarea solo lo implementa.

**Depende de `C-28`**, que está en la rama `ElDodas/merganser` (commit `2923815`) y todavía no está
en `main`. Partir de esa rama.

**Defecto.** En `Monitor.Record` (`internal/engine/monitor.go`), `m.anchored` guarda por ancla el
porcentaje máximo aceptado (`windowUsage`), pero no qué fuente lo dejó. Una lectura de `claude-api`
por debajo de un valor que dejó `claude-hud` cuenta como `decreased` y se descarta igual que si
viniera de la misma fuente. Como cada proceso reconstruye el ancla replayando el histórico
(`cmd/aisched/observations.go`), reiniciar `serve` no lo arregla.

**Caso real que hay que convertir en regresión**, cuenta `personal-claude`, semanal `weekly/all`,
ancla 2026-12-17T03:00Z, horas UTC:

| Muestra | Fuente | Hora | Semanal | Qué debe pasar |
|---|---|---|---|---|
| 6731 | `claude-api` | 12-10 20:39:34 | 52,4 % | aceptada |
| 6734 | `claude-api` | 12-10 20:44:34 | 0 %, reinicio `redeemed` | canje de `C-28` |
| 6763 | `claude-api` | 12-11 01:13:32 | 0 % | confirma el canje |
| 6770–6787 | `claude-hud` | 12-11 11:35–17:22 | 13 → 0 → 19 → 26 % | el 26 % queda anclado, por `claude-hud` |
| 6790–7052 | `claude-hud` | 12-11 17:27 → 12-13 16:51 | 0–13 % | descartadas por ventana (correcto hoy) |
| 7059 | `claude-api` | 12-13 16:54:55 | 3,9 % | queda pendiente, no se publica todavía |
| 7061 | `claude-api` | 12-13 16:57:22 | 4,1 % | **confirma: se publica 4,1 % de `claude-api`** |
| 7063, 7074 | `claude-api` | 12-13 17:00–17:14 | 4,3 %, 4,5 % | publicadas |

Las muestras están en `~/.local/share/aisched/aisched.db` (tablas `samples`, `windows` y
`reset_credits`, por `id`). Abrirla **solo en modo lectura** (`sqlite3 -readonly`). Para la
fixture, copiar porcentajes, anclas, horas e inventario, igual que hizo `C-28` en
`internal/engine/testdata/claude-redemption.json`: el repositorio es público, así que nada de
identificadores de cuenta reales, tokens ni correos.

**Qué hay que hacer.**

1. Que `windowUsage` guarde el rango de la fuente que dejó el valor anclado. El rango es
   `collect.CalibrationRank`. Si `engine` no puede importar `collect` sin crear un ciclo, mover la
   tabla a un paquete que puedan importar los dos (`model` vale), sin duplicarla.
2. Una bajada desde un valor anclado por una fuente de **menos rango** que la lectura entra por un
   camino pendiente con confirmación, como el de `pendingReset.redemption` de `C-28`: la primera
   lectura queda pendiente y la ventana conserva el valor anterior; se publica con la siguiente
   lectura de la **misma** fuente, con ancla compatible y consumo no decreciente.
3. Al confirmar, el ancla pasa a guardar el valor y el rango de la fuente de más rango.
4. Una bajada de una fuente de rango igual o menor que el del ancla sigue como hoy: se descarta por
   ventana, con el mismo `discard_reason`.
5. Mientras la bajada está pendiente, `status` dice que la semanal está pendiente de confirmación,
   no que se descartó.

**Aceptación**:

1. Test de regresión con la fixture del caso real: tras 7059 la semanal publicada sigue en el
   26 %; tras 7061 es 4,1 % con fuente `claude-api`; tras 7074 es 4,5 %.
2. Test: tras confirmarse la API en el 4,5 %, una lectura posterior de `claude-hud` al 3 % con la
   misma ancla se descarta por ventana, y una al 4 % o al 5 % se publica (dentro de la tolerancia
   de un punto). Una subida espuria de `claude-hud` por encima de la API no la frena esta guarda:
   eso es `C-29`.
3. Test: una única lectura de la API por debajo del ancla de `claude-hud`, sin una segunda, no se
   publica.
4. Test: una bajada de `claude-hud` bajo un ancla de `claude-api` sigue descartada, igual que hoy.
5. Los tests de `C-28` (`internal/engine/redemption_test.go`) y de reinicio anticipado siguen en
   verde sin cambios.
6. Con el binario de la rama, `aisched status --account personal-claude` publica la semanal de
   `claude-api` (≈4–5 %, no 26 %) y ya no muestra el aviso `usage decreased in the same window`
   para `weekly/all`.
7. `make check` en verde y `gofmt` limpio.

**No entra aquí**: la representación de la semanal de `claude-hud` retenida con la API caída
(`C-29`), ni el estado de autenticación (`C-30`), ni instalar el binario y reiniciar `serve`, que
se hace tras la revisión.

#### Revisión del 2026-12-13 · Claude

**Se acepta.** Commit `db87982`. Los siete criterios se cumplen:

1. `TestMonitorConfirmsClaudeAPISourceCorrection`: 26 % retenido tras 7059, 4,1 % de `claude-api`
   tras 7061 y 4,5 % tras 7074. La fixture usa `test-claude` y no lleva datos de la cuenta real.
2. `TestMonitorGuardsCorrectedAPIAnchor`: `claude-hud` al 3 % se descarta; al 4 % y al 5 % se publica.
3. `TestMonitorSourceCorrectionRequiresCompatibleSecondCapture`: una lectura sola, un duplicado,
   otra fuente o un consumo decreciente no confirman.
4. `TestMonitorRejectsHUDDropUnderAPIAnchor`: la guarda sigue igual de menos rango a más.
5. Los tests de canje y de reinicio anticipado pasan sin cambios.
6. Verificado en vivo, con el binario de la rama contra la base real: `status` publica la semanal
   al 5,2 % de `claude-api`, sin aviso. Instalado y `serve` reiniciado a las 17:43 UTC, con
   la petición del usuario de dejar funcionando su cuenta: `/v1/capacity` sirve sesión al
   15,1 % y semanal al 5,2 %, las dos de `claude-api` y con `observed_at` de las 17:43:32.
7. `go test ./...` en verde, `gofmt` limpio y cobertura de `internal/engine` al 90,9 %, frente al
   90,1 % que dejó `C-28`.

Un cambio que conviene saber, y que es correcto: el test `cross source, rounded reset` de
`regression_test.go` exigía descartar una bajada de `claude-hud` a `claude-api` en la ventana de
5 h. Ahora exige retenerla en la primera lectura y publicarla con la segunda. `ADR-009` no limita
la regla a la semanal, así que es lo que corresponde.

Dos detalles menores, ninguno bloquea:

1. La tabla de rangos pasó a `internal/model/ranking.go`, como pedía la especificación. Por el
   camino, `collect/ranking.go` perdió el comentario que explicaba el orden de cada par por
   referencia a `C-24`. Lo esencial sigue en el comentario nuevo.
2. Cambió el aviso de `status` de «weekly reset awaiting…» a «weekly usage awaiting…», porque
   ahora cubre también la corrección entre fuentes. Nada lo compara como cadena fuera de los tests.

---

## Fases 5 y 7

Objetivos, entregables y criterios en [`ROADMAP.md`](ROADMAP.md). **No se detallan hasta
cerrar la fase anterior**, para no planificar sobre estimaciones sin calibrar. La Fase 4 se
disolvió el 2026-12-07: ver el replanteo del roadmap.

Dependencia crítica de todo lo posterior: la calibración de los puntos semanales por ventana
completa. Las semillas de 16 (Codex) y 13 (Claude) vienen de los valores por omisión de
`quota-burn-for-t3`, que las declara estimaciones ajustables y no ratios del proveedor.
Mientras no haya observaciones propias, el motor planifica sobre una cifra heredada. `F2-5`
aborda la parte accionable: resolver el ratio por cuenta en lugar de por proveedor, con
override y calibración observada. La calibración de las semillas en sí sigue dependiendo de
acumular observaciones reales.
